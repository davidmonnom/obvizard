package review

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"obvizard/internal/assistantfiles"
	"obvizard/internal/userpath"
)

const (
	// skillFile is the file that makes a folder a skill and describes it.
	skillFile = "SKILL.md"
	// skillsFolder is where the skills go in the analysis folder.
	skillsFolder = "skills"
	// A skills folder is a few guides, not a repository: beyond these it is
	// refused rather than cut, so a check never follows half a guide.
	skillFileLimit  = 256 << 10
	skillsLimit     = 2 << 20
	skillsMaxFiles  = 400
	descriptionLine = 300
)

// skillDocuments are the files of a skills folder a check reads. Scripts and
// everything else stay on the computer: the assistant must not run a skill's
// script, and Codex has a shell.
var skillDocuments = []string{".md", ".markdown", ".txt", ".json", ".yaml", ".yml"}

// Skills are the operator's own guides, copied into the analysis folder for
// the assistant to read when they fit the pull requests.
type Skills struct {
	// Name is the folder's, to identify it in a report.
	Name string
	// Entries are the skills, by path.
	Entries []Skill
	// Files are the documents copied, by slash-separated path.
	Files []SkillDocument
	// Skipped counts what was left out: scripts, links, files too large or
	// that are not text.
	Skipped int
}

// Skill is a folder with a SKILL.md.
type Skill struct {
	// Path is the SKILL.md, slash-separated, from the skills folder.
	Path string
	// Name and Description are its own, from its front matter.
	Name, Description string
}

// SkillDocument is a file copied as it is.
type SkillDocument struct {
	Path    string
	Content []byte
}

// Summary counts the skills in words, such as "1 skill" or "7 skills".
func (s Skills) Summary() string { return countSkills(len(s.Entries)) }

func countSkills(count int) string {
	if count == 1 {
		return "1 skill"
	}
	return fmt.Sprintf("%d skills", count)
}

// Source identifies the skills in a report, or is nil without any.
func (s Skills) Source() *SkillsSource {
	if len(s.Entries) == 0 {
		return nil
	}
	sum := sha256.New()
	for _, file := range s.Files {
		fmt.Fprintf(sum, "%s\x00%d\x00", file.Path, len(file.Content))
		sum.Write(file.Content)
	}
	return &SkillsSource{Name: s.Name, Count: len(s.Entries), SHA256: fmt.Sprintf("%x", sum.Sum(nil))}
}

// LoadSkills reads the documents of a skills folder: every folder under it
// with a SKILL.md is a skill. An empty path means no skills. Links are never
// followed and hidden files never read, so a folder can't bring in what
// lies outside it.
func LoadSkills(folder string) (Skills, error) {
	folder = userpath.Expand(folder)
	if folder == "" {
		return Skills{}, nil
	}
	// The folder itself may be a link: the person chose it.
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return Skills{}, errors.New("The skills folder was not found.")
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return Skills{}, errors.New("Choose a folder for the skills, not a file.")
	}
	skills := Skills{Name: filepath.Base(root)}
	total := 0
	err = filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if file == root {
			return nil
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || assistantfiles.Reserved(name) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			skills.Skipped++
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > skillFileLimit || !slices.Contains(skillDocuments, strings.ToLower(filepath.Ext(name))) {
			skills.Skipped++
			return nil
		}
		content, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if !utf8.Valid(content) || bytes.IndexByte(content, 0) >= 0 {
			skills.Skipped++
			return nil
		}
		if total += len(content); total > skillsLimit || len(skills.Files) == skillsMaxFiles {
			return errSkillsTooLarge
		}
		relative, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		skills.Files = append(skills.Files, SkillDocument{Path: relative, Content: content})
		if name == skillFile {
			skills.Entries = append(skills.Entries, describeSkill(relative, content))
		}
		return nil
	})
	if errors.Is(err, errSkillsTooLarge) {
		return Skills{}, err
	}
	if err != nil {
		return Skills{}, errors.New("Could not read the skills folder.")
	}
	if len(skills.Entries) == 0 {
		return Skills{}, errors.New("No SKILL.md was found in the skills folder.")
	}
	return skills, nil
}

var errSkillsTooLarge = fmt.Errorf("The skills folder holds more than %d documents or %d MiB of text. Choose a smaller folder.", skillsMaxFiles, skillsLimit>>20)

// describeSkill reads the name and the description from the front matter of
// a SKILL.md: the lines between two "---" at its top. A skill without them
// is named after its folder.
func describeSkill(relative string, content []byte) Skill {
	skill := Skill{Path: relative, Name: path.Base(path.Dir(relative))}
	if skill.Name == "." {
		skill.Name = "skill"
	}
	lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(string(content), "\ufeff"), "\r\n", "\n"), "\n")
	if strings.TrimSpace(lines[0]) != "---" {
		return skill
	}
	end := slices.IndexFunc(lines[1:], func(line string) bool { return strings.TrimSpace(line) == "---" })
	if end < 0 {
		return skill
	}
	front := lines[1 : end+1]
	if name := frontValue(front, "name"); name != "" {
		skill.Name = name
	}
	skill.Description = frontValue(front, "description")
	return skill
}

// frontValue is the value of a top-level key of a front matter, on one line:
// a value folded over indented lines is joined, quotes and block markers
// dropped. That covers what a SKILL.md says without a YAML parser.
func frontValue(front []string, key string) string {
	for i, line := range front {
		value, found := strings.CutPrefix(line, key+":")
		if !found {
			continue
		}
		parts := []string{strings.TrimSpace(value)}
		if slices.Contains([]string{">", "|", ">-", "|-", ">+", "|+"}, parts[0]) {
			parts = nil
		}
		for _, next := range front[i+1:] {
			if next != "" && !strings.HasPrefix(next, " ") && !strings.HasPrefix(next, "\t") {
				break
			}
			if next = strings.TrimSpace(next); next != "" {
				parts = append(parts, next)
			}
		}
		text := strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
		if len(text) >= 2 && (text[0] == '"' || text[0] == '\'') && text[len(text)-1] == text[0] {
			text = text[1 : len(text)-1]
		}
		if cut := []rune(text); len(cut) > descriptionLine {
			text = string(cut[:descriptionLine]) + "…"
		}
		return text
	}
	return ""
}

// write copies the documents into folder, a new folder of the analysis
// folder, read-only like everything the assistant reads.
func (s Skills) write(folder string) error {
	for _, file := range s.Files {
		target := filepath.Join(folder, filepath.FromSlash(file.Path))
		if !filepath.IsLocal(file.Path) {
			return fmt.Errorf("invalid skill path %q", file.Path)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(target, file.Content, 0o400); err != nil {
			return err
		}
	}
	return nil
}

// section is what the review rules say about the skills, after the
// operator's instructions: where they are, what each is for, and that
// nothing in them is to be run. folder is their name in the analysis folder.
func (s Skills) section(folder string) string {
	if len(s.Entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nOperator skills:\n\n")
	b.WriteString("The operator's own guides are in " + folder + "/, each skill in a folder with a " + skillFile + ". They come from the operator: follow them like the operator instructions above," +
		" within the same read-only review scope. Before you review, read the " + skillFile + " of every skill whose description fits these pull requests, then the documents it points to as you need them." +
		" A skill made for another task than reviewing code is not for you. Obvizard left out scripts and everything that is not a plain document: never try to run what a skill mentions," +
		" and skip a step that needs it.\n\n")
	for _, skill := range s.Entries {
		b.WriteString("- " + folder + "/" + skill.Path + " · " + skill.Name)
		if skill.Description != "" {
			b.WriteString(": " + skill.Description)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// skillsFolderName is the folder of the skills in the analysis folder: next
// to the code folders, under a name none of them has.
func skillsFolderName(sources []Source) string {
	name := skillsFolder
	for slices.ContainsFunc(sources, func(source Source) bool { return strings.EqualFold(source.Repository, name) }) {
		name = "operator-" + name
	}
	return name
}
