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
	"regexp"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"obvizard/internal/assistantfiles"
	"obvizard/internal/userpath"
)

const (
	// skillFile is the file that makes a folder a skill and describes it.
	skillFile = "SKILL.md"
	// skillsFolder is where the skills go in the analysis folder.
	skillsFolder = "skills"
	// A skills folder is guides and the data they search, such as a few
	// thousand lessons, not a repository: beyond these it is refused rather
	// than cut, so a check never follows half a guide. Copying a document
	// shares nothing: only what the assistant reads goes to its provider.
	skillFileLimit  = 8 << 20
	skillsLimit     = 32 << 20
	skillsMaxFiles  = 400
	descriptionLine = 300
)

// skillDocuments are the files of a skills folder a check reads: guides, and
// data searched one line at a time, such as JSON Lines. Scripts and everything
// else stay on the computer: the assistant must not run a skill's script, and
// Codex has a shell.
var skillDocuments = []string{".md", ".markdown", ".txt", ".json", ".jsonl", ".yaml", ".yml"}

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
	// Chosen says the person ticked these skills for the check, rather than
	// leaving the assistant all of the folder's to pick from: the assistant
	// then applies each one.
	Chosen bool
	// Needs are, for each skill by path, the other skills its guides point
	// to, such as "../odoo-guidelines/SKILL.md": they go with it.
	Needs map[string][]string
	// Shares are, for each skill by path, the documents outside every skill
	// its guides point to, such as "../shared/glossary.md": they go with it
	// too.
	Shares map[string][]string
	// Needed are the skills shared only because a chosen one points to
	// them, by path: the assistant reads them where the chosen one says.
	Needed []string
}

// Skill is a folder with a SKILL.md.
type Skill struct {
	// Path is the SKILL.md, slash-separated, from the skills folder. It
	// identifies the skill when a check is approved with it.
	Path string `json:"path"`
	// Name and Description are its own, from its front matter.
	Name        string `json:"name"`
	Description string `json:"description"`
}

// SkillOption is a skill to tick for a check, with the skills that go with
// it: those it points to, by path.
type SkillOption struct {
	Path        string   `json:"path"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Needs       []string `json:"needs"`
}

// Options are the skills to choose from, in the folder's order.
func (s Skills) Options() []SkillOption {
	options := make([]SkillOption, len(s.Entries))
	for i, skill := range s.Entries {
		options[i] = SkillOption{Path: skill.Path, Name: skill.Name, Description: skill.Description, Needs: s.Needs[skill.Path]}
		if options[i].Needs == nil {
			options[i].Needs = []string{}
		}
	}
	return options
}

// SkillDocument is a file copied as it is.
type SkillDocument struct {
	Path    string
	Content []byte
}

// Summary counts the skills in words, such as "1 skill" or "7 skills".
func (s Skills) Summary() string {
	if len(s.Entries) == 1 {
		return "1 skill"
	}
	return fmt.Sprintf("%d skills", len(s.Entries))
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
	source := &SkillsSource{Name: s.Name, Count: len(s.Entries), SHA256: fmt.Sprintf("%x", sum.Sum(nil))}
	if s.Chosen {
		for _, skill := range s.Entries {
			source.Skills = append(source.Skills, SkillRef{Path: skill.Path, Name: skill.Name, Needed: slices.Contains(s.Needed, skill.Path)})
		}
	}
	return source
}

// Choose keeps the skills a check was approved with, by the path of their
// SKILL.md, the skills they point to, the documents in their folders and
// those outside every skill they point to: nothing else is shared. No path means all of them, the whole
// folder as it is. A path the folder no longer holds is refused, so a check
// never reads other skills than those approved.
func (s Skills) Choose(paths []string) (Skills, error) {
	if len(paths) == 0 {
		return s, nil
	}
	for _, wanted := range paths {
		if !slices.ContainsFunc(s.Entries, func(skill Skill) bool { return skill.Path == wanted }) {
			return Skills{}, fmt.Errorf("%s is no longer in the skills folder. Start the check again to choose its skills.", wanted)
		}
	}
	// What a chosen skill points to goes with it, and what that points to:
	// the dialog showed them as shared with it.
	chosen := Skills{Name: s.Name, Chosen: true}
	paths = slices.Clone(paths)
	for i := 0; i < len(paths); i++ {
		for _, need := range s.Needs[paths[i]] {
			if !slices.Contains(paths, need) {
				paths = append(paths, need)
				chosen.Needed = append(chosen.Needed, need)
			}
		}
	}
	for _, skill := range s.Entries {
		if slices.Contains(paths, skill.Path) {
			chosen.Entries = append(chosen.Entries, skill)
		}
	}
	// A document belongs to the nearest skill above it only: a skill nested
	// in a chosen one, or the rest of a folder with a SKILL.md of its own,
	// is not shared unless it is chosen too. A document outside every skill
	// goes when a shared skill points to it.
	var pointed []string
	for _, skill := range paths {
		pointed = append(pointed, s.Shares[skill]...)
	}
	for _, file := range s.Files {
		owner, owned := s.owner(file.Path)
		if owned && slices.Contains(paths, owner) || !owned && slices.Contains(pointed, file.Path) {
			chosen.Files = append(chosen.Files, file)
		}
	}
	return chosen, nil
}

// skillReference is a relative path, in a Markdown link, a table or a
// sentence: up to another skill, such as "../odoo-guidelines/SKILL.md", or
// down to one nested in the skill, such as "security/SKILL.md" or
// "./security/". Only those that lead to a document of the skills folder,
// or to one of its folders, count.
var skillReference = regexp.MustCompile("[^\\s()\\[\\]<>\"'`|,;:*#?]*/[^\\s()\\[\\]<>\"'`|,;:*#?]*")

// link records, for each skill, the other skills its guides point to with
// a relative path that leads to a document of theirs, or to their folder,
// whether above it or nested in it.
// Data files are not read for it: a lesson quoting a path is not a pointer.
func (s *Skills) link() {
	folders := map[string]bool{}
	files := map[string]bool{}
	for _, file := range s.Files {
		files[file.Path] = true
		for dir := path.Dir(file.Path); dir != "."; dir = path.Dir(dir) {
			folders[dir] = true
		}
	}
	for _, file := range s.Files {
		if ext := strings.ToLower(path.Ext(file.Path)); ext != ".md" && ext != ".markdown" {
			continue
		}
		from, ok := s.owner(file.Path)
		if !ok {
			continue
		}
		for _, reference := range skillReference.FindAllString(string(file.Content), -1) {
			// A path ending a sentence or emphasis: "read ../security/SKILL.md."
			reference = strings.TrimRight(reference, ".!_~}")
			// An absolute path, or what a URL leaves after its scheme, is not
			// in the skills folder.
			if strings.HasPrefix(reference, "/") {
				continue
			}
			target := path.Join(path.Dir(file.Path), reference)
			if target == "." || target == ".." || strings.HasPrefix(target, "../") || (!files[target] && !folders[target]) {
				continue
			}
			probe := target
			if folders[target] {
				probe = target + "/" + skillFile
			}
			if to, ok := s.owner(probe); ok {
				if to != from {
					s.Needs = addOnce(s.Needs, from, to)
				}
				continue
			}
			// Outside every skill: the document, or those of the folder.
			for _, document := range s.Files {
				if _, owned := s.owner(document.Path); !owned && (document.Path == target || strings.HasPrefix(document.Path, target+"/")) {
					s.Shares = addOnce(s.Shares, from, document.Path)
				}
			}
		}
	}
}

// addOnce adds value to the list of key, unless it holds it already.
func addOnce(lists map[string][]string, key, value string) map[string][]string {
	if lists == nil {
		lists = map[string][]string{}
	}
	if !slices.Contains(lists[key], value) {
		lists[key] = append(lists[key], value)
	}
	return lists
}

// owner is the skill a document belongs to, by the path of its SKILL.md: the
// one whose folder holds it most closely. A document outside every skill has
// none.
func (s Skills) owner(file string) (string, bool) {
	owner, closest := "", -1
	for _, skill := range s.Entries {
		folder := path.Dir(skill.Path)
		// The folder's length orders the skills holding the file: the longest
		// is the nearest. The skills folder itself, ".", holds every file.
		length := 0
		if folder != "." {
			if !strings.HasPrefix(file, folder+"/") {
				continue
			}
			length = len(folder)
		}
		if length > closest {
			owner, closest = skill.Path, length
		}
	}
	return owner, closest >= 0
}

// LoadSkills reads the documents of a skills folder: every folder under it
// with a SKILL.md is a skill. An empty path means no skills. Hidden files are
// never read and links are followed only to a folder that is itself a skill,
// as people link the skills they keep elsewhere: never to a file, never from
// inside a linked skill, and never to a folder that holds the skills folder
// or the home folder. So a folder can't bring in what lies outside it, other
// than skills.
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
	walk := skillsWalk{skills: Skills{Name: filepath.Base(root)}, barred: []string{root}}
	if home, err := os.UserHomeDir(); err == nil {
		if home, err = filepath.EvalSymlinks(home); err == nil {
			walk.barred = append(walk.barred, home)
		}
	}
	err = walk.read(root, "", true)
	if errors.Is(err, errSkillsTooLarge) {
		return Skills{}, err
	}
	if err != nil {
		return Skills{}, errors.New("Could not read the skills folder.")
	}
	if len(walk.skills.Entries) == 0 {
		return Skills{}, errors.New("No SKILL.md was found in the skills folder.")
	}
	walk.skills.link()
	return walk.skills, nil
}

// skillsWalk gathers the documents of a skills folder and of the skills it
// links to, within one budget.
type skillsWalk struct {
	skills Skills
	total  int
	// barred are the skills folder and the home folder: a link to either,
	// or to a folder holding them, would share far more than a skill.
	barred []string
}

// read adds the documents under dir, named from prefix in the skills folder.
// followLinks is false inside a linked skill.
func (w *skillsWalk) read(dir, prefix string, followLinks bool) error {
	return filepath.WalkDir(dir, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if file == dir {
			return nil
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || assistantfiles.Reserved(name) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			w.skills.Skipped++
			return nil
		}
		relative, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		relative = path.Join(prefix, filepath.ToSlash(relative))
		if entry.Type()&fs.ModeSymlink != 0 {
			if target, ok := linkedSkill(file); ok && followLinks && !w.holdsBarred(target) {
				return w.read(target, relative, false)
			}
			w.skills.Skipped++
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
			w.skills.Skipped++
			return nil
		}
		content, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if !utf8.Valid(content) || bytes.IndexByte(content, 0) >= 0 {
			w.skills.Skipped++
			return nil
		}
		if w.total += len(content); w.total > skillsLimit || len(w.skills.Files) == skillsMaxFiles {
			return errSkillsTooLarge
		}
		w.skills.Files = append(w.skills.Files, SkillDocument{Path: relative, Content: content})
		if name == skillFile {
			w.skills.Entries = append(w.skills.Entries, describeSkill(relative, content))
		}
		return nil
	})
}

// holdsBarred says whether folder is the skills folder or the home folder,
// or holds one of them.
func (w *skillsWalk) holdsBarred(folder string) bool {
	return slices.ContainsFunc(w.barred, func(barred string) bool {
		inside, err := filepath.Rel(folder, barred)
		return err == nil && filepath.IsLocal(inside)
	})
}

// linkedSkill is the folder a link leads to, when that folder is a skill: it
// holds a SKILL.md of its own, not a link to one.
func linkedSkill(link string) (string, bool) {
	target, err := filepath.EvalSymlinks(link)
	if err != nil {
		return "", false
	}
	if info, err := os.Stat(target); err != nil || !info.IsDir() {
		return "", false
	}
	if info, err := os.Lstat(filepath.Join(target, skillFile)); err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return target, true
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

// skillStoreName is the folder, next to the kept analysis folders, that
// holds one copy of each skill document they share.
const skillStoreName = "skill-documents"

// write copies the documents into folder, a new folder of the analysis
// folder, read-only like everything the assistant reads.
func (s Skills) write(folder string) error {
	return s.writeShared(folder, "")
}

// writeShared is write, but with a store each document is kept there once
// and linked into folder: the kept checks of a large skills folder then
// share its documents rather than each holding a copy.
func (s Skills) writeShared(folder, store string) error {
	for _, file := range s.Files {
		target := filepath.Join(folder, filepath.FromSlash(file.Path))
		if !filepath.IsLocal(file.Path) {
			return fmt.Errorf("invalid skill path %q", file.Path)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if store != "" && linkStored(store, target, file.Content) {
			continue
		}
		if err := os.WriteFile(target, file.Content, 0o400); err != nil {
			return err
		}
	}
	return nil
}

// linkStored links target to the stored copy of content, named by its
// SHA-256, storing it first. It says false when it could not, such as on
// another disk: the caller copies the document instead.
func linkStored(store, target string, content []byte) bool {
	stored := filepath.Join(store, fmt.Sprintf("%x", sha256.Sum256(content)))
	existing, err := os.ReadFile(stored)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if !storeDocument(store, stored, content) {
			return false
		}
	case err != nil || !bytes.Equal(existing, content):
		return false
	}
	return os.Link(stored, target) == nil
}

// storeDocument writes content to stored, read-only, all at once: a check
// never links a document half written.
func storeDocument(store, stored string, content []byte) bool {
	if os.MkdirAll(store, 0o700) != nil {
		return false
	}
	temp, err := os.CreateTemp(store, ".new-*")
	if err != nil {
		return false
	}
	_, writeErr := temp.Write(content)
	closeErr := temp.Close()
	if writeErr != nil || closeErr != nil || os.Chmod(temp.Name(), 0o400) != nil || os.Rename(temp.Name(), stored) != nil {
		_ = os.Remove(temp.Name())
		return false
	}
	return true
}

// PruneSkillStore removes the stored skill documents that no kept check
// links to any more, under root, the folder of the kept checks. A document
// stored a moment ago and not linked yet may go too: its check copies it.
func PruneSkillStore(root string) error {
	store := filepath.Join(root, skillStoreName)
	entries, err := os.ReadDir(store)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if stat, ok := info.Sys().(*syscall.Stat_t); !ok || uint64(stat.Nlink) > 1 {
			continue
		}
		if err := os.Remove(filepath.Join(store, entry.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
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
		" within the same read-only review scope.")
	if s.Chosen {
		// A description often says when to use the skill, such as "when asked
		// for a niche review": nobody asks in words here, the tick does.
		b.WriteString(" The operator chose the skills below for this check: apply every one of them. Before you review, read the " + skillFile + " of each and follow its steps, then the documents it points to as you need them." +
			" Choosing a skill is the request its description waits for, such as being asked for a particular kind of review: never skip one because no one asked for it in words." +
			" Report what each skill finds with the other findings, and in coverageGaps a step of a skill you could not take.")
		if len(s.Needed) > 0 {
			b.WriteString(" The skills marked \"pointed to\" were not chosen: they are here because a chosen skill points to them, so read them where it sends you.")
		}
	} else {
		b.WriteString(" Before you review, read the " + skillFile + " of every skill whose description fits these pull requests, then the documents it points to as you need them." +
			" A skill made for another task than reviewing code is not for you.")
	}
	b.WriteString(" Obvizard left out scripts and everything that is not a plain document: never try to run what a skill mentions." +
		" When a step runs a script or a command to search a skill's data, search the data file it reads yourself instead, with your search tool and the terms the step would have used," +
		" then read the lines that match: a large data file is for searching, not for reading whole. Skip a step that needs anything else, such as GitHub or the network.\n\n")
	for _, skill := range s.Entries {
		b.WriteString("- " + folder + "/" + skill.Path + " · " + skill.Name)
		if slices.Contains(s.Needed, skill.Path) {
			b.WriteString(" (pointed to)")
		}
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
