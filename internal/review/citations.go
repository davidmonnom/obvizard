package review

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"obvizard/internal/agent"
)

const (
	citationRetryLimit = 90 * time.Second
	citationMaxTurns   = 12
	// citationReserve leaves time to validate corrections before the deadline.
	citationReserve = 5 * time.Second
)

// rejection is a finding whose citation couldn't be verified. ID is its
// one-based position in the assistant's answer.
type rejection struct {
	ID      int     `json:"id"`
	Finding Finding `json:"finding"`
	Reason  string  `json:"reason"`
}

type correction struct {
	ID          int    `json:"id"`
	PullRequest string `json:"pullRequest"`
	Repository  string `json:"repository"`
	Path        string `json:"path"`
	Line        int    `json:"line"`
	Evidence    string `json:"evidence"`
}

// apply moves a rejected finding to the corrected citation.
func (c correction) apply(finding Finding) candidate {
	finding.PullRequest, finding.Repository = c.PullRequest, c.Repository
	finding.Path, finding.Line = c.Path, c.Line
	return candidate{Finding: finding, Evidence: c.Evidence}
}

// retryCitations asks the assistant once to correct the rejected citations. A
// correction returned twice for the same ID is ignored.
func (r *run) retryCitations(ctx context.Context, rejected []rejection) (map[int]correction, error) {
	limit := citationRetryLimit
	if deadline, ok := ctx.Deadline(); ok {
		limit = min(limit, time.Until(deadline)-citationReserve)
		if limit <= 0 {
			return nil, context.DeadlineExceeded
		}
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	promptPath, err := writePrompt(r.dir, "citation-prompt.md", citationRules, r.instructions, "")
	if err != nil {
		return nil, err
	}
	schema, err := withRepositories(citationSchema, citationRepositoryPath, r.sources)
	if err != nil {
		return nil, err
	}
	input, err := json.Marshal(struct {
		Sources  []Source    `json:"sources"`
		Rejected []rejection `json:"rejectedCitations"`
	}{r.sources, rejected})
	if err != nil {
		return nil, err
	}
	// The retry is a conversation of its own, which nobody continues: it is
	// never kept.
	result, err := r.Agent.Run(ctx, agent.Task{
		Dir: r.dir, PromptPath: promptPath, Schema: schema, Effort: string(r.effort), MaxTurns: citationMaxTurns,
		Input: snapshotFolders(r.sources) + " Correct only these rejected citations:\n" + string(input),
	}, r.observer(StageReport))
	if err != nil {
		return nil, err
	}
	r.citations = &result.Consumption
	var answer struct {
		Corrections []correction `json:"corrections"`
	}
	if json.Unmarshal(result.Output, &answer) != nil || answer.Corrections == nil {
		return nil, fmt.Errorf("%s did not return citation corrections.", r.Agent.Name())
	}
	corrections := make(map[int]correction, len(rejected))
	seen := make(map[int]bool, len(rejected))
	for _, c := range answer.Corrections {
		if seen[c.ID] {
			delete(corrections, c.ID)
			continue
		}
		seen[c.ID] = true
		corrections[c.ID] = c
	}
	return corrections, nil
}
