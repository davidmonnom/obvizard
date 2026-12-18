package odoo

import (
	"testing"

	"obvizard/internal/addons"
	"obvizard/internal/github"
)

func TestLinksToRunbotAndTasks(t *testing.T) {
	pr, _ := github.ParsePullRequest("https://github.com/odoo/odoo/pull/310990")
	links := Addon{}.Links(addons.PullDetails{
		PR:            pr,
		HeadBranch:    "saas-20.1-fix-pos_sale-pay-in-pos-in-mobile-vpan",
		HeadLabel:     "odoo-dev:saas-20.1-fix-pos_sale-pay-in-pos-in-mobile-vpan",
		CommitMessage: "[FIX] pos_sale: pay in PoS on mobile\n\nThe button was hidden.\n\ntask-6742960",
		// The same task again, then another written differently.
		Description: "Fixes the button.\n\nTask: 6742960\nOPW 0123456",
	})
	want := []addons.Link{
		{Label: "Runbot", URL: "https://runbot.odoo.com/runbot/bundle/odoo-dev:saas-20.1-fix-pos_sale-pay-in-pos-in-mobile-vpan"},
		{Label: "Task 6742960", URL: "https://www.odoo.com/odoo/all-tasks/6742960"},
		{Label: "Task 123456", URL: "https://www.odoo.com/odoo/all-tasks/123456"},
	}
	if len(links) != len(want) {
		t.Fatalf("links = %+v", links)
	}
	for i := range want {
		if links[i] != want[i] {
			t.Errorf("link %d = %+v, want %+v", i, links[i], want[i])
		}
	}
}

func TestTaskReferencesAsPeopleWriteThem(t *testing.T) {
	for text, want := range map[string]string{
		"task-6742960":           "6742960",
		"Task-ID: 6742960":       "6742960",
		"task_id=6742960":        "6742960",
		"task #6742960":          "6742960",
		"opw-4123456":            "4123456",
		"OPW: 4123456":           "4123456",
		"see task 6742960 first": "6742960",
		"multitask-6742960":      "",
		"task-12":                "",
		"desktop 6742960":        "",
	} {
		pr, _ := github.ParsePullRequest("https://github.com/odoo/enterprise/pull/1")
		links := Addon{}.Links(addons.PullDetails{PR: pr, CommitMessage: text})
		got := ""
		if len(links) > 0 {
			got = links[0].URL[len("https://www.odoo.com/odoo/all-tasks/"):]
		}
		if got != want {
			t.Errorf("%q gives task %q, want %q", text, got, want)
		}
	}
}

func TestLinksOnlyForOdoo(t *testing.T) {
	pr, _ := github.ParsePullRequest("https://github.com/acme/app/pull/1")
	if links := (Addon{}).Links(addons.PullDetails{PR: pr, HeadBranch: "main", CommitMessage: "task-6742960"}); links != nil {
		t.Fatalf("links for another organisation: %+v", links)
	}
	// Without a branch, a deleted fork for one, there is no bundle to link.
	odoo, _ := github.ParsePullRequest("https://github.com/odoo/odoo/pull/1")
	if links := (Addon{}).Links(addons.PullDetails{PR: odoo}); links != nil {
		t.Fatalf("links without a branch or task: %+v", links)
	}
}

func TestRunbotBundleOfTheForkBranch(t *testing.T) {
	pr, _ := github.ParsePullRequest("https://github.com/odoo/odoo/pull/1")
	for _, tc := range []struct{ branch, label, want string }{
		// A fork's "master" is not Odoo's: the label tells them apart.
		{"master", "odoo-dev:master", "odoo-dev:master"},
		{"master-fix-x", "odoo-dev:master-fix-x", "odoo-dev:master-fix-x"},
		// Without a label, or with one of another branch, the branch's name.
		{"master-fix-x", "", "master-fix-x"},
		{"master-fix-x", "odoo-dev:other", "master-fix-x"},
		{"master-fix-x", ":master-fix-x", "master-fix-x"},
		// Escaped as one part of the path.
		{"fix/a b", "odoo-dev:fix/a b", "odoo-dev:fix%2Fa%20b"},
	} {
		links := Addon{}.Links(addons.PullDetails{PR: pr, HeadBranch: tc.branch, HeadLabel: tc.label})
		if want := "https://runbot.odoo.com/runbot/bundle/" + tc.want; len(links) != 1 || links[0].URL != want {
			t.Errorf("%s (%s) links to %+v, want %s", tc.branch, tc.label, links, want)
		}
	}
}
