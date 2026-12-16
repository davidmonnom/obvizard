package tools

import (
	"path/filepath"
	"strings"
	"testing"
)

// symbolsCheck is an analysis folder whose code declares and uses symbols in
// Python, JavaScript and Go, with tests: files alone, or a Git worktree.
func symbolsCheck(t *testing.T, history bool) *Workspace {
	t.Helper()
	repo := t.TempDir()
	files := map[string]string{
		"app/orders.py": "class Order:\n    def total(self):\n        return self.subtotal() + tax(self)\n\n\n" +
			"def tax(order):\n    return 0\n\nRATE = 0.2\nsubtotals = RATE == 1\n",
		"app/ui.js": "export function total(order) { return order.total; }\nconst format = (n) => n.toFixed(2);\n" +
			"class Cart {\n    total() {\n        return format(1);\n    }\n}\nexport const totals = total(1);\n" +
			"const handlers = {\n    refresh: function () {},\n    reload: async () => {},\n};\n",
		"pkg/order.go":             "package pkg\n\nfunc (o *Order) Total() int { return tax(o) }\n\ntype Order struct{}\n",
		"app/tests/test_orders.py": "from app.orders import tax\n\n\ndef test_tax():\n    assert tax(None) == 0\n",
		"app/ui.test.js":           "import { total } from \"./ui\";\ntotal({});\n",
		"docs/orders.md":           "tax and total are in orders.py\n",
	}
	for name, content := range files {
		write(t, filepath.Join(repo, filepath.FromSlash(name)), content)
	}
	dir := t.TempDir()
	// The pull request changes one of the tests.
	write(t, filepath.Join(dir, "code.diff"), "diff --git a/app/tests/test_orders.py b/app/tests/test_orders.py\n"+
		"--- a/app/tests/test_orders.py\n+++ b/app/tests/test_orders.py\n@@ -4,1 +4,2 @@\n def test_tax():\n+    assert tax(None) == 0\n")
	m := Manifest{Sources: []Source{{Folder: "code", SHA: strings.Repeat("a", 40), BaseSHA: strings.Repeat("b", 40), PullURL: pullURL}}, Tools: Names(Generic())}
	if history {
		gitIn(t, repo, "init", "--quiet", "--initial-branch=main")
		gitIn(t, repo, "add", ".")
		gitIn(t, repo, "commit", "--quiet", "-m", "Add the code")
		m.Sources[0].SHA = gitIn(t, repo, "rev-parse", "HEAD")
		m.Sources[0].BaseSHA = m.Sources[0].SHA
		gitIn(t, repo, "worktree", "add", "--quiet", "--detach", filepath.Join(dir, "code"), m.Sources[0].SHA)
		m.Git = gitPath(t)
	} else {
		for name, content := range files {
			write(t, filepath.Join(dir, "code", filepath.FromSlash(name)), content)
		}
	}
	if err := WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	w, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// places are the "path:line" a tool listed, in order.
func places(output string) []string {
	var found []string
	for _, line := range strings.Split(output, "\n") {
		if parts := strings.SplitN(line, ": ", 2); len(parts) == 2 && strings.HasPrefix(parts[0], "code/") {
			found = append(found, strings.TrimPrefix(parts[0], "code/"))
		}
	}
	return found
}

func TestSymbolToolsFindDeclarationsUsesAndTests(t *testing.T) {
	for _, history := range []bool{false, true} {
		name := map[bool]string{false: "files", true: "history"}[history]
		t.Run(name, func(t *testing.T) {
			if history {
				gitPath(t)
			}
			w := symbolsCheck(t, history)
			run := func(tool Tool, args Arguments) string {
				t.Helper()
				out, err := tool.Run(t.Context(), w, args)
				if err != nil {
					t.Fatalf("%s(%v): %v", tool.Name, args, err)
				}
				return out
			}
			has := func(found []string, want ...string) bool {
				if len(found) != len(want) {
					return false
				}
				for _, place := range want {
					if !contains(found, place) {
						return false
					}
				}
				return true
			}
			for symbol, want := range map[string][]string{
				// A function, a method of a JavaScript class and of a Python one, but not "totals".
				"total": {"app/orders.py:2", "app/ui.js:1", "app/ui.js:4"},
				"tax":   {"app/orders.py:6"},
				// An arrow function, a constant, a type with its Go and Python declarations.
				"format":  {"app/ui.js:2"},
				"RATE":    {"app/orders.py:9"},
				"Order":   {"app/orders.py:1", "pkg/order.go:5"},
				"Total":   {"pkg/order.go:3"},
				"refresh": {"app/ui.js:10"},
				"reload":  {"app/ui.js:11"},
				// The last part of a dotted name.
				"Order.total": {"app/orders.py:2", "app/ui.js:1", "app/ui.js:4"},
			} {
				if found := places(run(definitionTool, Arguments{"symbol": symbol})); !has(found, want...) {
					t.Errorf("definition of %s = %v, want %v", symbol, found, want)
				}
			}
			if out := run(definitionTool, Arguments{"symbol": "missing"}); !strings.HasPrefix(out, "No declaration of missing") {
				t.Errorf("definition of a missing symbol = %q", out)
			}
			if found := places(run(definitionTool, Arguments{"symbol": "total", "paths": []any{"*.py"}})); !has(found, "app/orders.py:2") {
				t.Errorf("definition in Python only = %v", found)
			}

			// Uses, without the declaration, in the code, the tests and the notes.
			if found := places(run(referencesTool, Arguments{"symbol": "tax"})); !has(found,
				"app/orders.py:3", "pkg/order.go:3", "app/tests/test_orders.py:1", "app/tests/test_orders.py:5", "docs/orders.md:1") {
				t.Errorf("references to tax = %v", found)
			}
			if found := places(run(referencesTool, Arguments{"symbol": "format"})); !has(found, "app/ui.js:5") {
				t.Errorf("references to format = %v", found)
			}
			if out := run(referencesTool, Arguments{"symbol": "Total"}); !strings.HasPrefix(out, "No use of Total") {
				t.Errorf("references to an unused method = %q", out)
			}

			// The tests of a file by its module name, the changed one marked.
			out := run(relatedTestsTool, Arguments{"path": "app/orders.py"})
			if !strings.HasPrefix(out, "1 test files mention orders in code:") ||
				!strings.Contains(out, "code/app/tests/test_orders.py [changed by the pull request]: 1 lines mention orders, first at 1:") {
				t.Errorf("tests of orders.py = %q", out)
			}
			out = run(relatedTestsTool, Arguments{"symbol": "total", "path": "app/ui.js"})
			if !strings.HasPrefix(out, "1 test files mention ui or total in code:") || !strings.Contains(out, "code/app/ui.test.js: 3 lines mention ui and total, first at 1:") {
				t.Errorf("tests of total in ui.js = %q", out)
			}
			if out := run(relatedTestsTool, Arguments{"symbol": "Cart"}); !strings.HasPrefix(out, "No test file mentions Cart") {
				t.Errorf("tests of an untested class = %q", out)
			}
			for _, tool := range []Tool{definitionTool, referencesTool} {
				if _, err := tool.Run(t.Context(), w, Arguments{"symbol": "a b; rm"}); err == nil {
					t.Errorf("%s accepted something that isn't a name", tool.Name)
				}
			}
			if _, err := relatedTestsTool.Run(t.Context(), w, Arguments{}); err == nil {
				t.Error("related_tests answered without a path or a symbol")
			}
			if _, err := relatedTestsTool.Run(t.Context(), w, Arguments{"path": "../etc/passwd"}); err == nil {
				t.Error("related_tests accepted a path outside the repository")
			}
		})
	}
}

func contains(list []string, item string) bool {
	for _, each := range list {
		if each == item {
			return true
		}
	}
	return false
}
