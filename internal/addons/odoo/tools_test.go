package odoo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"obvizard/internal/github"
	"obvizard/internal/gitrepo"
	"obvizard/internal/tools"
)

// odooCheck lays out Community and Enterprise like a check of an Odoo pull
// request with its context repository: as archives, searched without Git, or
// with history as Git worktrees.
func odooCheck(t *testing.T, history bool) *tools.Workspace {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"odoo/addons/sale/__manifest__.py": "{'name': 'Sales'}\n",
		"odoo/addons/sale/models/sale_order.py": "from odoo import models\n\n\nclass SaleOrder(models.Model):\n" +
			"    _name = 'sale.order'\n    _inherit = ['portal.mixin', 'mail.thread']\n\n    def action_confirm(self):\n" +
			"        self.env.ref('sale.email_template_edi_sale')\n",
		"odoo/addons/sale/models/sale_order_line.py": "class SaleOrderLine(models.Model):\n    _name = 'sale.order.line'\n",
		"odoo/addons/sale/views/sale_order_views.xml": "<odoo>\n    <record id=\"view_order_form\" model=\"ir.ui.view\">\n" +
			"        <field name=\"name\">sale.order.form</field>\n        <field name=\"model\">sale.order</field>\n" +
			"        <field name=\"arch\" type=\"xml\"><form/></field>\n    </record>\n" +
			"    <record id=\"email_template_edi_sale\" model=\"mail.template\">\n        <field name=\"model_id\" ref=\"model_sale_order\"/>\n    </record>\n</odoo>\n",
		"odoo/addons/sale/security/ir.model.access.csv":     "id,name\naccess_sale_order,sale.order\n",
		"odoo/addons/sale_stock/__manifest__.py":            "{'name': 'Sales Stock'}\n",
		"odoo/addons/sale_stock/models/sale_order.py":       "class SaleOrder(models.Model):\n    _inherit = 'sale.order'\n",
		"enterprise/sale_subscription/__manifest__.py":      "{'name': 'Subscriptions'}\n",
		"enterprise/sale_subscription/models/sale_order.py": "class SaleOrder(models.Model):\n    _inherit = \"sale.order\"\n",
		"enterprise/sale_subscription/models/sub.py":        "class Sub(models.Model):\n    _name = 'sale.sub'\n    _inherits = {'sale.order': 'order_id'}\n",
		"enterprise/sale_subscription/views/sale_order_views.xml": "<odoo>\n    <record id=\"sale_subscription_order_view_form\" model=\"ir.ui.view\">\n" +
			"        <field name=\"model\">sale.order</field>\n        <field name=\"inherit_id\" ref=\"sale.view_order_form\"/>\n    </record>\n</odoo>\n",
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := tools.Manifest{
		Sources: []tools.Source{
			{Folder: "odoo", SHA: strings.Repeat("a", 40), BaseSHA: strings.Repeat("b", 40), PullURL: "https://github.com/odoo/odoo/pull/1"},
			{Folder: "enterprise", SHA: strings.Repeat("c", 40)},
		},
		Tools: []string{"odoo_model", "odoo_xmlid", "odoo_views"},
	}
	if history {
		// Each folder becomes a worktree of a repository holding its files.
		git, err := exec.LookPath("git")
		if err != nil {
			t.Skip("Git is not installed")
		}
		m.Git = git
		for i, source := range m.Sources {
			folder := filepath.Join(dir, source.Folder)
			repo := t.TempDir()
			git := func(args ...string) string {
				cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
				cmd.Env = append(gitrepo.Environment(""), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			git("init", "--quiet")
			git("--work-tree", folder, "add", "--all")
			git("commit", "--quiet", "-m", "Code")
			m.Sources[i].SHA = git("rev-parse", "HEAD")
			if err := os.RemoveAll(folder); err != nil {
				t.Fatal(err)
			}
			git("worktree", "add", "--quiet", "--detach", folder, m.Sources[i].SHA)
		}
		m.Sources[0].BaseSHA = m.Sources[0].SHA
	}
	if err := tools.WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	w, err := tools.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func runTool(t *testing.T, w *tools.Workspace, tool tools.Tool, args tools.Arguments, wants ...string) string {
	t.Helper()
	out, err := tool.Run(t.Context(), w, args)
	if err != nil {
		t.Fatalf("%s %v: %v", tool.Name, args, err)
	}
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("%s %v lacks %q:\n%s", tool.Name, args, want, out)
		}
	}
	return out
}

func TestToolsAreOfferedForOdooOnly(t *testing.T) {
	odoo, _ := github.ParsePullRequest("https://github.com/odoo/enterprise/pull/1")
	other, _ := github.ParsePullRequest("https://github.com/acme/odoo/pull/1")
	if got := tools.Names((Addon{}).Tools([]github.PullRequest{other, odoo})); strings.Join(got, ",") != "odoo_model,odoo_views,odoo_xmlid" {
		t.Errorf("tools = %q", got)
	}
	if got := (Addon{}).Tools([]github.PullRequest{other}); got != nil {
		t.Errorf("tools for another repository = %v", got)
	}
}

func TestModelToolFollowsTheModelAcrossRepositories(t *testing.T) {
	for _, history := range []bool{false, true} {
		t.Run(map[bool]string{false: "archive", true: "git"}[history], func(t *testing.T) { testModelToolFollowsTheModelAcrossRepositories(t, odooCheck(t, history)) })
	}
}

func testModelToolFollowsTheModelAcrossRepositories(t *testing.T, w *tools.Workspace) {
	out := runTool(t, w, modelTool, tools.Arguments{"model": "sale.order"},
		"Defined in (_name):\n  odoo/addons/sale/models/sale_order.py:5 class SaleOrder\n",
		"odoo/addons/sale_stock/models/sale_order.py:2 class SaleOrder",
		"enterprise/sale_subscription/models/sale_order.py:2 class SaleOrder",
		"Delegated to by (_inherits):\n  enterprise/sale_subscription/models/sub.py:3 class Sub",
	)
	if strings.Contains(out, "sale_order_line.py") {
		t.Errorf("a longer model name matched:\n%s", out)
	}
	runTool(t, w, modelTool, tools.Arguments{"model": "sale.order", "repository": "enterprise"}, "enterprise/")
	if out := runTool(t, w, modelTool, tools.Arguments{"model": "sale.order", "repository": "enterprise"}); strings.Contains(out, "odoo/addons") {
		t.Errorf("searched outside the repository named:\n%s", out)
	}
	if _, err := modelTool.Run(t.Context(), w, tools.Arguments{"model": "sale.order'; rm"}); err == nil {
		t.Error("an invalid model name was accepted")
	}
}

func TestXMLIDToolFindsDefinitionsAndReferences(t *testing.T) {
	for _, history := range []bool{false, true} {
		t.Run(map[bool]string{false: "archive", true: "git"}[history], func(t *testing.T) { testXMLIDToolFindsDefinitionsAndReferences(t, odooCheck(t, history)) })
	}
}

func testXMLIDToolFindsDefinitionsAndReferences(t *testing.T, w *tools.Workspace) {
	runTool(t, w, xmlidTool, tools.Arguments{"xmlid": "sale.view_order_form"},
		"Defined in:\n  odoo/addons/sale/views/sale_order_views.xml:2:",
		"Referenced in:\n  enterprise/sale_subscription/views/sale_order_views.xml:4:",
	)
	runTool(t, w, xmlidTool, tools.Arguments{"xmlid": "sale.email_template_edi_sale"},
		"odoo/addons/sale/views/sale_order_views.xml:7:", "odoo/addons/sale/models/sale_order.py:9:")
	runTool(t, w, xmlidTool, tools.Arguments{"xmlid": "access_sale_order"}, "odoo/addons/sale/security/ir.model.access.csv:2:")
	if out := runTool(t, w, xmlidTool, tools.Arguments{"xmlid": "sale_stock.view_order_form"}); out != "Nothing found for sale_stock.view_order_form." {
		t.Errorf("found a record of another module:\n%s", out)
	}
}

func TestViewsToolNamesEachView(t *testing.T) {
	for _, history := range []bool{false, true} {
		t.Run(map[bool]string{false: "archive", true: "git"}[history], func(t *testing.T) { testViewsToolNamesEachView(t, odooCheck(t, history)) })
	}
}

func testViewsToolNamesEachView(t *testing.T, w *tools.Workspace) {
	runTool(t, w, viewsTool, tools.Arguments{"model": "sale.order"},
		"odoo/addons/sale/views/sale_order_views.xml:4 sale.view_order_form\n",
		"enterprise/sale_subscription/views/sale_order_views.xml:3 sale_subscription.sale_subscription_order_view_form (inherits sale.view_order_form)",
	)
}

func TestOdooNoiseIsLeftOut(t *testing.T) {
	odoo, _ := github.ParsePullRequest("https://github.com/odoo/odoo/pull/1")
	other, _ := github.ParsePullRequest("https://github.com/acme/app/pull/1")
	cases := map[string]bool{
		"addons/sale/i18n/fr.po":                   true,
		"addons/sale/i18n/sale.pot":                true,
		"addons/l10n_be/i18n_extra/nl.po":          true,
		"addons/web/static/lib/luxon/luxon.js":     true,
		"addons/web/static/src/x.min.js":           true,
		"addons/web/static/src/x.min.css":          true,
		"addons/sale/models/sale_order.py":         false,
		"addons/sale/i18n/README.md":               false,
		"odoo/tools/lib/helper.py":                 false,
		"addons/web/static/src/core/l10n/dates.js": false,
	}
	for file, want := range cases {
		if got := (Addon{}).Ignored(odoo, file); got != want {
			t.Errorf("Ignored(%s) = %v", file, got)
		}
	}
	if (Addon{}).Ignored(other, "addons/sale/i18n/fr.po") {
		t.Error("noise of another repository was left out")
	}
}

func TestInstructionsAreForOdooOnly(t *testing.T) {
	odoo, _ := github.ParsePullRequest("https://github.com/odoo/enterprise/pull/1")
	other, _ := github.ParsePullRequest("https://github.com/acme/app/pull/1")
	if text := (Addon{}).Instructions([]github.PullRequest{other, odoo}); !strings.Contains(text, "odoo_model") || !strings.HasPrefix(text, "## Odoo") {
		t.Errorf("instructions = %q", text)
	}
	if text := (Addon{}).Instructions([]github.PullRequest{other}); text != "" {
		t.Errorf("instructions for another repository = %q", text)
	}
}
