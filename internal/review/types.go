// Package review runs a check: it reads up to five pull requests from GitHub,
// checks their code out into an analysis folder (Git worktrees, or archives
// without Git), asks a coding assistant to look for obvious problems, and
// keeps only the findings it can verify in the code.
package review

import "obvizard/internal/agent"

// Effort is how thorough the assistant is asked to be.
type Effort string

const (
	EffortLow    Effort = "low"
	EffortMedium Effort = "medium"
	EffortHigh   Effort = "high"
)

// ValidEffort reports whether s names an effort level: one the assistants
// accept.
func ValidEffort(s string) bool { return agent.ValidEffort(s) }

// Stage is a step of a check, reported with each progress message.
type Stage string

const (
	StageSetup   Stage = "setup"
	StageGitHub  Stage = "github"
	StageSources Stage = "sources"
	// StageAssistant is the assistant reading the code, whichever it is.
	StageAssistant Stage = "assistant"
	StageReport    Stage = "report"
)

// formerStageAssistant is how StageAssistant was saved when Claude Code was
// the only assistant.
const formerStageAssistant Stage = "claude"

// CurrentStage is the stage a saved journal entry belongs to: journals
// saved by earlier versions still read.
func CurrentStage(saved Stage) Stage {
	if saved == formerStageAssistant {
		return StageAssistant
	}
	return saved
}

// Observer receives progress while a check runs.
type Observer interface {
	Progress(stage Stage, message string)
	Usage(agent.Usage)
}

// The JSON names below are stored in the database with each report: keep
// them stable.

// Report is the verified result of a check.
type Report struct {
	Language string `json:"language"`
	// Agent is the assistant that wrote the report, such as "Codex".
	Agent        string             `json:"agent,omitempty"`
	Summary      string             `json:"summary"`
	Complete     bool               `json:"complete"`
	Findings     []Finding          `json:"findings"`
	Sources      []Source           `json:"sources"`
	Omitted      int                `json:"omitted"`
	CoverageGaps []string           `json:"coverageGaps,omitempty"`
	Omissions    []Omission         `json:"omissions,omitempty"`
	Instructions *InstructionSource `json:"instructions,omitempty"`
	// Skills identifies the operator's skills the check could read, if any.
	Skills *SkillsSource `json:"skills,omitempty"`
	// Conversation names the conversation that wrote the report, to continue
	// it. Reports saved before conversations were kept have none.
	Conversation string `json:"conversation,omitempty"`
	// Usage is what the assistant used. Reports saved before it was
	// recorded have none.
	Usage *Usage `json:"usage,omitempty"`
	// Raw is the assistant's result as it gave it, before Obvizard verified
	// the findings and laid them out: what it wrote in its own words while
	// it worked or, when it wrote nothing else, its structured answer. Reports
	// saved before it was kept have none.
	Raw string `json:"raw,omitempty"`
}

// WithoutRaw returns the report without the assistant's own words: to hand
// the report back to an assistant, which would otherwise read it twice.
func (r Report) WithoutRaw() Report {
	r.Raw = ""
	return r
}

// Usage is what the assistant used for a check: the review itself, the
// correction of its citations when there was one, and both together.
type Usage struct {
	Review    agent.Consumption  `json:"review"`
	Citations *agent.Consumption `json:"citations,omitempty"`
	Total     agent.Consumption  `json:"total"`
	// Tools says whether Obvizard's tools were offered, and History whether
	// the code had its Git history: what changes how much a check reads.
	Tools   bool `json:"tools"`
	History bool `json:"history"`
}

// Finding is a point the assistant raised, with a citation verified in the code.
type Finding struct {
	PullRequest string     `json:"pullRequest"`
	Repository  string     `json:"repository,omitempty"`
	Kind        string     `json:"kind,omitempty"`
	Severity    string     `json:"severity,omitempty"`
	InDiff      bool       `json:"inDiff"`
	Path        string     `json:"path"`
	Line        int        `json:"line"`
	Title       string     `json:"title"`
	Scenario    string     `json:"scenario"`
	Impact      string     `json:"impact"`
	Excerpt     []CodeLine `json:"excerpt,omitempty"`
	// SuggestedComment is what a reviewer could post on the pull request
	// about it, as the assistant wrote it. Older reports have none.
	SuggestedComment string `json:"suggestedComment,omitempty"`
	// URL opens the cited line on GitHub: among the pull request's changes
	// at the commit checked when it adds the line, otherwise in the file at
	// that commit. Obvizard sets it once the citation is verified; older
	// reports have none.
	URL string `json:"url,omitempty"`
	// FileURL opens the line in the file at the commit checked, for when
	// the pull request has moved on and its changes no longer show that
	// commit, such as after a force-push. Set only with a URL among the
	// changes.
	FileURL string `json:"fileUrl,omitempty"`
}

// CodeLine is one line of a finding's excerpt.
type CodeLine struct {
	Line int    `json:"line"`
	Text string `json:"text"`
	// Kind is added, removed or context.
	Kind string `json:"kind"`
}

// Source is a repository the assistant read, at one commit. PullURL is empty for a
// repository added only as context.
type Source struct {
	Repository string `json:"repository"`
	SHA        string `json:"sha"`
	PullURL    string `json:"pullUrl,omitempty"`
	BaseSHA    string `json:"baseSha,omitempty"`
	// Branch is the branch the pull request goes into; HeadBranch is its own.
	Branch     string `json:"branch,omitempty"`
	HeadBranch string `json:"headBranch,omitempty"`
	Title      string `json:"title,omitempty"`
	Files      int    `json:"files,omitempty"`
	Additions  int    `json:"additions,omitempty"`
	Deletions  int    `json:"deletions,omitempty"`
}

// Omission is a finding left out because its citation couldn't be verified.
type Omission struct {
	Repository string `json:"repository,omitempty"`
	Path       string `json:"path,omitempty"`
	Line       int    `json:"line,omitempty"`
	Reason     string `json:"reason"`
}

// SkillsSource identifies the skills a check could read.
type SkillsSource struct {
	// Name is the skills folder's.
	Name string `json:"name"`
	// Count is how many skills the check could read.
	Count  int    `json:"count"`
	SHA256 string `json:"sha256"`
	// Skills are the ones chosen for the check, when some of the folder's
	// were: none when it could read them all.
	Skills []SkillRef `json:"skills,omitempty"`
}

// SkillRef names a skill a check could read.
type SkillRef struct {
	// Path is its SKILL.md, from the skills folder.
	Path string `json:"path"`
	Name string `json:"name"`
	// Needed says it was not chosen, but a chosen skill points to it.
	Needed bool `json:"needed,omitempty"`
}

// InstructionSource identifies the guidelines file used for a check.
type InstructionSource struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}
