// Package odoo adapts Obvizard to Odoo Community (odoo/odoo) and Odoo
// Enterprise (odoo/enterprise). The two repositories share their branches
// and call each other's code, so a change in one is best read with the other.
package odoo

import (
	"fmt"

	"obvizard/internal/addons"
	"obvizard/internal/github"
)

const owner = "odoo"

// counterpart maps each Odoo repository to the other one.
var counterpart = map[string]string{
	"odoo":       "odoo/enterprise",
	"enterprise": "odoo/odoo",
}

// Addon is the Odoo addon.
type Addon struct{}

var _ addons.Addon = Addon{}

// Name is how people call these repositories.
func (Addon) Name() string { return "Odoo" }

func isOdoo(pr github.PullRequest) bool {
	_, ok := counterpart[pr.Repo]
	return pr.Owner == owner && ok
}

// ContextRepository offers the other Odoo repository for a single Odoo pull
// request, so the assistant can follow calls between Community and Enterprise.
func (Addon) ContextRepository(pulls []github.PullRequest) string {
	if len(pulls) != 1 || !isOdoo(pulls[0]) {
		return ""
	}
	return counterpart[pulls[0].Repo]
}

// CheckPulls requires Community and Enterprise pull requests checked together
// to target the same branch, since the two repositories share their branches.
// Pull requests from other repositories are left alone.
func (Addon) CheckPulls(pulls []addons.Pull) error {
	var first *addons.Pull
	for i := range pulls {
		if !isOdoo(pulls[i].PR) {
			continue
		}
		if first == nil {
			first = &pulls[i]
		} else if pulls[i].BaseBranch != first.BaseBranch {
			return fmt.Errorf("The pull requests target different branches (%s and %s).", first.BaseBranch, pulls[i].BaseBranch)
		}
	}
	return nil
}
