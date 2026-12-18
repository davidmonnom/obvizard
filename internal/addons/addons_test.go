package addons

import (
	"testing"

	"obvizard/internal/github"
	"obvizard/internal/tools"
)

// linking links every pull request to the same page, as the odoo and
// enterprise pull requests of one branch share a runbot bundle.
type linking struct{ links []Link }

func (linking) Name() string                                  { return "Linking" }
func (linking) AllTools() []tools.Tool                        { return nil }
func (linking) ContextRepository([]github.PullRequest) string { return "" }
func (linking) CheckPulls([]Pull) error                       { return nil }
func (linking) Tools([]github.PullRequest) []tools.Tool       { return nil }
func (linking) Instructions([]github.PullRequest) string      { return "" }
func (linking) Ignored(github.PullRequest, string) bool       { return false }
func (l linking) Links(PullDetails) []Link                    { return l.links }

func TestLinksAreGatheredOnce(t *testing.T) {
	runbot := Link{Label: "Runbot", URL: "https://runbot.odoo.com/runbot/bundle/x"}
	task := Link{Label: "Task 1", URL: "https://www.odoo.com/odoo/all-tasks/12345"}
	links := Set{linking{[]Link{runbot}}, linking{[]Link{runbot, task}}}.Links(PullDetails{})
	if len(links) != 2 || links[0] != runbot || links[1] != task {
		t.Fatalf("links = %+v", links)
	}
	if (Set{}).Links(PullDetails{}) != nil {
		t.Fatal("links without addons")
	}
}
