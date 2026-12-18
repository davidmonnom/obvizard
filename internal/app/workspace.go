package app

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"obvizard/internal/agent"
	"obvizard/internal/claude"
	"obvizard/internal/codex"
	"obvizard/internal/gitrepo"
	"obvizard/internal/review"
	"obvizard/internal/userpath"
)

// WorkspaceConfig is what the user chose in Settings.
type WorkspaceConfig struct {
	// Instructions is the path to the check guidelines.
	Instructions string `json:"instructions"`
	// Skills is the path to a folder of skills, or "" without any.
	Skills string `json:"skills,omitempty"`
	// LocalClones is a folder holding the person's own clones of GitHub
	// repositories, such as their workspace, or "" without any. The first
	// check of one of these repositories copies its history from there.
	LocalClones string `json:"localClones,omitempty"`
	// Agent is the assistant that reads the code: claude (the default) or codex.
	Agent agent.Kind `json:"agent,omitempty"`
	// Claude is the path to Claude Code, or "" to find it.
	Claude string `json:"claude"`
	// Codex is the path to Codex, or "" to find it.
	Codex string `json:"codex,omitempty"`
	// UI preferences only: what the approval of a check starts with. The
	// review service still requires approval per check.
	PreselectContext    bool `json:"preselectContext,omitempty"`
	PreselectDiscussion bool `json:"preselectDiscussion,omitempty"`
	PreselectCI         bool `json:"preselectCI,omitempty"`
}

// CheckResult says whether a setting is ready, in words for the user.
type CheckResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// WorkspaceReport checks each setting.
type WorkspaceReport struct {
	Instructions CheckResult `json:"instructions"`
	Skills       CheckResult `json:"skills"`
	LocalClones  CheckResult `json:"localClones"`
	Claude       CheckResult `json:"claude"`
	Codex        CheckResult `json:"codex"`
}

// WorkspaceService checks the settings and opens file pickers.
type WorkspaceService struct {
	// repositories are the Git clones checks read, or nil without Git.
	repositories *gitrepo.Store
}

// CodexUsage is the last rate limits Codex recorded on this computer.
type CodexUsage struct {
	Usage agent.Usage `json:"usage"`
	// RecordedAt is when Codex recorded them, in Unix milliseconds, or 0 when it never did.
	RecordedAt int64 `json:"recordedAt"`
}

// CodexUsage asks Codex, at path or where it is usually installed, for the account's
// current rate limits. When Codex can't answer (signed out, offline, an older
// version), it falls back to the last limits recorded in the Codex session logs,
// which include the logs of the checks run by Obvizard.
func (*WorkspaceService) CodexUsage(ctx context.Context, path string) (CodexUsage, error) {
	if resolved, err := codex.Resolve(path); err == nil {
		if usage, err := codex.New(resolved).LiveUsage(ctx); err == nil && (usage.FiveHour != nil || usage.SevenDay != nil) {
			return CodexUsage{Usage: usage, RecordedAt: time.Now().UnixMilli()}, nil
		}
	}
	usage, at, err := codex.LatestUsage(codex.Home())
	if err != nil || at.IsZero() {
		return CodexUsage{}, err
	}
	return CodexUsage{Usage: usage, RecordedAt: at.UnixMilli()}, nil
}

// ChoosePath asks for a file, or a folder, and returns "" when cancelled.
func (*WorkspaceService) ChoosePath(directory bool) (string, error) {
	title := "Choose a file"
	if directory {
		title = "Choose a folder"
	}
	return application.Get().Dialog.OpenFile().
		CanChooseFiles(!directory).
		CanChooseDirectories(directory).
		SetTitle(title).
		SetButtonText("Choose").
		PromptForSingleSelection()
}

// CheckWorkspace checks that the guidelines and both assistants can be used.
func (s *WorkspaceService) CheckWorkspace(ctx context.Context, config WorkspaceConfig) WorkspaceReport {
	return WorkspaceReport{
		Instructions: checkInstructions(config.Instructions),
		Skills:       checkSkills(config.Skills),
		LocalClones:  checkLocalClones(ctx, s.repositories, config.LocalClones),
		Claude:       checkClaude(ctx, config.Claude),
		Codex:        checkCodex(ctx, config.Codex),
	}
}

func checkInstructions(path string) CheckResult {
	instructions, err := review.LoadInstructions(path)
	if err != nil {
		return CheckResult{Message: err.Error()}
	}
	return CheckResult{OK: true, Message: fmt.Sprintf("Ready. The assistant will follow %s.", instructions.Name)}
}

// Skills lists the skills of a folder, for the person to choose those a
// check reads. No folder means no skills.
func (*WorkspaceService) Skills(folder string) ([]review.Skill, error) {
	skills, err := review.LoadSkills(folder)
	if err != nil {
		return nil, err
	}
	if skills.Entries == nil {
		return []review.Skill{}, nil
	}
	return skills.Entries, nil
}

// checkSkills accepts no folder at all: skills are optional.
func checkSkills(path string) CheckResult {
	skills, err := review.LoadSkills(path)
	if err != nil {
		return CheckResult{Message: err.Error()}
	}
	if len(skills.Entries) == 0 {
		return CheckResult{OK: true}
	}
	message := fmt.Sprintf("Ready. %s to choose from for each check. Documents: %d.", skills.Summary(), len(skills.Files))
	if skills.Skipped > 0 {
		message += fmt.Sprintf(" Left on this computer, such as scripts: %d.", skills.Skipped)
	}
	return CheckResult{OK: true, Message: message}
}

// checkLocalClones lists the repositories found in the local clones folder,
// which is optional.
func checkLocalClones(ctx context.Context, repositories *gitrepo.Store, folder string) CheckResult {
	folder = userpath.Expand(folder)
	if folder == "" {
		return CheckResult{OK: true}
	}
	if repositories == nil {
		return CheckResult{Message: "Git 2.32 or newer wasn't found, so local clones can't be used."}
	}
	found, err := repositories.FindLocalClones(ctx, folder)
	if err != nil {
		return CheckResult{Message: err.Error()}
	}
	if len(found) == 0 {
		return CheckResult{Message: "No clone of a GitHub repository with fetched branches was found in this folder or the folders directly in it."}
	}
	names := make([]string, 0, len(found))
	for repository, clone := range found {
		names = append(names, fmt.Sprintf("%s in %s", repository, filepath.Base(clone.Path)))
	}
	slices.Sort(names)
	return CheckResult{OK: true, Message: "Ready. Found " + strings.Join(names, ", ") + "."}
}

func checkClaude(ctx context.Context, path string) CheckResult {
	path, err := claude.Resolve(path)
	if err != nil {
		return CheckResult{Message: err.Error()}
	}
	version, err := claude.Version(ctx, claude.Sandboxed(path))
	if err != nil {
		return CheckResult{Message: err.Error()}
	}
	return CheckResult{OK: true, Message: version + " · " + path}
}

func checkCodex(ctx context.Context, path string) CheckResult {
	path, err := codex.Resolve(path)
	if err != nil {
		return CheckResult{Message: err.Error()}
	}
	version, err := codex.Version(ctx, codex.New(path))
	if err != nil {
		return CheckResult{Message: err.Error()}
	}
	return CheckResult{OK: true, Message: version + " · " + path}
}
