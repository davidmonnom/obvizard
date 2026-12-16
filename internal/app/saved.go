package app

import (
	"encoding/json"
	"regexp"
	"strings"

	"obvizard/internal/agent"
	"obvizard/internal/review"
	"obvizard/internal/storage"
)

// The JSON names below are stored in the database with each check: keep
// them stable. Until Go saved the reports, the page saved the same shape.

// SavedRun is a finished check as it is saved with its draft.
type SavedRun struct {
	// Status is always done: only checks that ended well are saved.
	Status  JobStatus      `json:"status"`
	Entries []JournalEntry `json:"entries"`
	// Started and Ended are Unix milliseconds, or 0.
	Started int64         `json:"started,omitempty"`
	Ended   int64         `json:"ended,omitempty"`
	Report  review.Report `json:"report"`
	// Agent is the assistant's program name, such as "Codex".
	Agent  string        `json:"agent,omitempty"`
	Effort review.Effort `json:"effort,omitempty"`
	// Generation is the launch that wrote the report, or 0 for reports
	// saved before launches were numbered.
	Generation int64 `json:"generation,omitempty"`
	// Previous are the findings of the check before this one, to show what
	// changed: nil for a first check.
	Previous []PastFinding `json:"previous"`
	// PreviousUsage is what the check before this one used, when it said.
	PreviousUsage *agent.Consumption `json:"previousUsage,omitempty"`
}

// PastFinding is a finding as remembered from the check before, enough to
// say what changed since.
type PastFinding struct {
	Title      string `json:"title"`
	Path       string `json:"path"`
	Repository string `json:"repository,omitempty"`
}

// Triage is what the person decided about the findings of a report.
type Triage struct {
	// Generation is the launch whose report the choices were made on. When
	// a newer report is saved, the page carries the choices to the findings
	// it reports again, then saves them against it.
	Generation int64 `json:"generation"`
	// Choices are TriageHandled or TriageDismissed, by the page's finding id.
	Choices map[string]string `json:"choices"`
}

// The choices a person can make about a finding.
const (
	TriageHandled   = "handled"
	TriageDismissed = "dismissed"
)

// SavedReview is a check of the queue, with its last result if it has one.
type SavedReview struct {
	storage.Draft
	// Generation is the latest launch of the check, or 0 before the first:
	// a reloaded page only follows again a check of that launch.
	Generation int64 `json:"generation"`
	// Run is nil before the first result, and for one that can't be read.
	Run    *SavedRun `json:"run"`
	Triage *Triage   `json:"triage"`
}

// State is everything a window needs to start.
type State struct {
	Reviews []SavedReview `json:"reviews"`
	// Preferences are the saved values by storage.Preference.
	Preferences map[string]string `json:"preferences"`
	// Version is the application's, or "" when the build doesn't say.
	Version string `json:"version"`
	Limits  Limits `json:"limits"`
}

// Limits are the bounds Go enforces that the page also needs, to stay within
// them before asking: they are said once, here.
type Limits struct {
	// JournalEntries is how many progress messages a check keeps.
	JournalEntries int `json:"journalEntries"`
	// ChatMessage is the longest message about a check, in characters.
	ChatMessage int `json:"chatMessage"`
	// MinSidebarWidth and MaxSidebarWidth are in pixels.
	MinSidebarWidth int `json:"minSidebarWidth"`
	MaxSidebarWidth int `json:"maxSidebarWidth"`
	// Accents are the accent colours a person can choose, in the order shown.
	Accents []storage.Accent `json:"accents"`
}

func limits() Limits {
	return Limits{
		JournalEntries: maxJournalEntries, ChatMessage: chatMessageLimit,
		MinSidebarWidth: storage.MinSidebarWidth, MaxSidebarWidth: storage.MaxSidebarWidth,
		Accents: storage.Accents(),
	}
}

// savedReview reads a review as the page shows it. A run that can't be read
// is left out, so one broken report never hides the other checks.
func savedReview(saved storage.Review) SavedReview {
	review := SavedReview{Draft: saved.Draft, Generation: saved.Generation}
	run, ok := decodeRun(saved.Report)
	if !ok {
		return review
	}
	// The column says which launch wrote the report, also for those the
	// page saved without naming it.
	run.Generation = saved.ReportGeneration
	review.Run = &run
	review.Triage = decodeTriage(saved.Triage)
	return review
}

// decodeRun reads a saved run. The first versions saved the bare report.
func decodeRun(saved string) (SavedRun, bool) {
	var shape struct {
		Report  json.RawMessage `json:"report"`
		Summary *string         `json:"summary"`
	}
	if saved == "" || json.Unmarshal([]byte(saved), &shape) != nil {
		return SavedRun{}, false
	}
	run := SavedRun{Status: JobDone}
	switch {
	case len(shape.Report) > 0 && string(shape.Report) != "null":
		if json.Unmarshal([]byte(saved), &run) != nil {
			return SavedRun{}, false
		}
	case shape.Summary != nil:
		if json.Unmarshal([]byte(saved), &run.Report) != nil {
			return SavedRun{}, false
		}
	default:
		return SavedRun{}, false
	}
	run.Status = JobDone
	if run.Entries == nil {
		run.Entries = []JournalEntry{}
	}
	for i := range run.Entries {
		run.Entries[i].Stage = review.CurrentStage(run.Entries[i].Stage)
	}
	if run.Report.Findings == nil {
		run.Report.Findings = []review.Finding{}
	}
	if run.Report.Sources == nil {
		run.Report.Sources = []review.Source{}
	}
	if !review.ValidEffort(string(run.Effort)) {
		run.Effort = ""
	}
	return run, true
}

// decodeTriage reads saved choices, keeping only the valid ones. It returns
// nil when there are none.
func decodeTriage(saved string) *Triage {
	var triage Triage
	if saved == "" || json.Unmarshal([]byte(saved), &triage) != nil {
		return nil
	}
	for id, choice := range triage.Choices {
		if !validChoice(choice) {
			delete(triage.Choices, id)
		}
	}
	if len(triage.Choices) == 0 {
		return nil
	}
	return &triage
}

func validChoice(choice string) bool {
	return choice == TriageHandled || choice == TriageDismissed
}

// savedRun is the run to save for a check that ended well, given what was
// saved for its draft until then.
func savedRun(job ReviewJob, previous storage.Review) SavedRun {
	run := SavedRun{
		Status: JobDone, Entries: job.Entries, Started: job.Started, Ended: job.Ended,
		Report: *job.Report, Agent: job.Agent, Effort: job.Effort, Generation: job.Generation,
	}
	if run.Report.Agent != "" {
		run.Agent = run.Report.Agent
	}
	before, ok := decodeRun(previous.Report)
	if !ok {
		return run
	}
	run.Previous = pastFindings(before.Report.Findings)
	if before.Report.Usage != nil {
		total := before.Report.Usage.Total
		run.PreviousUsage = &total
	}
	// Choices the page hasn't carried yet were made on the report before
	// the saved one: the new report keeps comparing with that one, so the
	// choices and the findings they are about stay together.
	if triage := decodeTriage(previous.Triage); triage != nil && triage.Generation != previous.ReportGeneration && before.Previous != nil {
		run.Previous = before.Previous
	}
	return run
}

func pastFindings(findings []review.Finding) []PastFinding {
	past := make([]PastFinding, len(findings))
	for i, finding := range findings {
		past[i] = PastFinding{Title: finding.Title, Path: finding.Path, Repository: finding.Repository}
	}
	return past
}

// earlierFindings are the findings of the saved check with what was decided
// about each, for the next check of the same pull requests.
func earlierFindings(saved storage.Review) []review.Earlier {
	run, ok := decodeRun(saved.Report)
	if !ok {
		return nil
	}
	// Choices the page hasn't carried yet are about the report before.
	var choices map[string]string
	if triage := decodeTriage(saved.Triage); triage != nil && triage.Generation == saved.ReportGeneration {
		choices = triage.Choices
	}
	earlier := make([]review.Earlier, len(run.Report.Findings))
	for i, f := range run.Report.Findings {
		earlier[i] = review.Earlier{
			Repository: f.Repository, Path: f.Path, Title: f.Title, Severity: f.Severity, Kind: f.Kind,
			Choice: choices[findingID(f)],
		}
	}
	return earlier
}

// notWord is what findingID replaces with a space in a title.
var notWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// findingID is the id the page saves choices under: the repository, the
// path and the title in lower case without punctuation, as findingId does in
// frontend/src/lib/triage.ts. The two must stay the same.
func findingID(f review.Finding) string {
	title := strings.TrimSpace(notWord.ReplaceAllString(strings.ToLower(f.Title), " "))
	return f.Repository + "\n" + f.Path + "\n" + title
}
