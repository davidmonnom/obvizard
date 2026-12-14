package odoo

import (
	"testing"

	"obvizard/internal/addons"
	"obvizard/internal/github"
)

func pr(t *testing.T, url string) github.PullRequest {
	t.Helper()
	parsed, err := github.ParsePullRequest(url)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestContextRepositoryOffersTheOtherOdooRepository(t *testing.T) {
	cases := map[string]string{
		"https://github.com/odoo/odoo/pull/1":          "odoo/enterprise",
		"https://github.com/odoo/enterprise/pull/1":    "odoo/odoo",
		"https://github.com/odoo/documentation/pull/1": "",
		"https://github.com/acme/odoo/pull/1":          "",
	}
	for url, want := range cases {
		if got := (Addon{}).ContextRepository([]github.PullRequest{pr(t, url)}); got != want {
			t.Errorf("ContextRepository(%s) = %q, want %q", url, got, want)
		}
	}
	pair := []github.PullRequest{pr(t, "https://github.com/odoo/odoo/pull/1"), pr(t, "https://github.com/odoo/enterprise/pull/2")}
	if got := (Addon{}).ContextRepository(pair); got != "" {
		t.Errorf("a pair got context %q", got)
	}
}

func TestCheckPullsRequiresOdooPairsOnTheSameBranch(t *testing.T) {
	community, enterprise := pr(t, "https://github.com/odoo/odoo/pull/1"), pr(t, "https://github.com/odoo/enterprise/pull/2")
	other := pr(t, "https://github.com/acme/app/pull/3")
	if err := (Addon{}).CheckPulls([]addons.Pull{{PR: community, BaseBranch: "18.0"}, {PR: enterprise, BaseBranch: "17.0"}}); err == nil {
		t.Error("Odoo pair on different branches was accepted")
	}
	if err := (Addon{}).CheckPulls([]addons.Pull{{PR: community, BaseBranch: "18.0"}, {PR: enterprise, BaseBranch: "18.0"}}); err != nil {
		t.Errorf("Odoo pair on the same branch: %v", err)
	}
	if err := (Addon{}).CheckPulls([]addons.Pull{{PR: community, BaseBranch: "18.0"}, {PR: other, BaseBranch: "main"}}); err != nil {
		t.Errorf("mixed pair: %v", err)
	}
	// With a third pull request from elsewhere, the Odoo ones must still share their branch.
	if err := (Addon{}).CheckPulls([]addons.Pull{{PR: other, BaseBranch: "main"}, {PR: community, BaseBranch: "18.0"}, {PR: enterprise, BaseBranch: "17.0"}}); err == nil {
		t.Error("Odoo pull requests on different branches were accepted next to another one")
	}
	if err := (Addon{}).CheckPulls([]addons.Pull{{PR: other, BaseBranch: "main"}, {PR: community, BaseBranch: "18.0"}, {PR: enterprise, BaseBranch: "18.0"}}); err != nil {
		t.Errorf("three pull requests: %v", err)
	}
}
