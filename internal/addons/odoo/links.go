package odoo

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"obvizard/internal/addons"
)

var (
	// taskReference finds the task of an Odoo change as people write it in a
	// commit message or a description: "task-6742960", "Task: 6742960",
	// "Task: #6742960", "task-id: 6742960", "opw-6742960" or "OPW 6742960".
	taskReference = regexp.MustCompile(`(?i)\b(?:task|opw)(?:[ _-]*id)?(?:[ \t]*[:#=-])*[ \t]*([0-9]{5,9})\b`)
)

// tasksShown bounds the task links of one pull request: a message quoting
// many tasks is about them, not the one it does.
const tasksShown = 3

// Links points an Odoo pull request to its runbot bundle, where its builds
// are, and to the tasks its head commit message or description name.
func (Addon) Links(pull addons.PullDetails) []addons.Link {
	if pull.PR.Owner != owner {
		return nil
	}
	var links []addons.Link
	if bundle := runbotBundle(pull); bundle != "" {
		links = append(links, addons.Link{Label: "Runbot", URL: bundle})
	}
	var tasks []string
	for _, text := range []string{pull.CommitMessage, pull.Description} {
		for _, match := range taskReference.FindAllStringSubmatch(text, -1) {
			if id := strings.TrimLeft(match[1], "0"); id != "" && !slices.Contains(tasks, id) && len(tasks) < tasksShown {
				tasks = append(tasks, id)
			}
		}
	}
	for _, id := range tasks {
		links = append(links, addons.Link{Label: "Task " + id, URL: fmt.Sprintf("https://www.odoo.com/odoo/all-tasks/%s", id)})
	}
	return links
}

// runbotBundle opens the runbot bundle of a pull request. Runbot finds it by
// the head's label, "odoo-dev:master-fix-x", which names the fork's branch
// alone; by the branch's name otherwise, which could also be Odoo's own
// "master". Either way it redirects to the bundle's page, whose slug, such as
// "master-fix-x-553232", ends with an id only runbot knows.
func runbotBundle(pull addons.PullDetails) string {
	name := pull.HeadBranch
	if owner, branch, ok := strings.Cut(pull.HeadLabel, ":"); ok && owner != "" && branch == pull.HeadBranch {
		name = pull.HeadLabel
	}
	if name == "" {
		return ""
	}
	return "https://runbot.odoo.com/runbot/bundle/" + url.PathEscape(name)
}
