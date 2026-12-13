package review

import "testing"

// GitHub's file list gives a diff without index lines; added, removed and
// patch-less files must still be read like a regular diff.
func TestNewDiffReadsDiffRebuiltFromFiles(t *testing.T) {
	d := newDiff([]byte("diff --git a/new.py b/new.py\n--- /dev/null\n+++ b/new.py\n@@ -0,0 +1,2 @@\n+one\n+two\n" +
		"diff --git a/old.py b/old.py\n--- a/old.py\n+++ /dev/null\n@@ -1 +0,0 @@\n-gone\n" +
		"diff --git a/logo.png b/logo.png\n--- a/logo.png\n+++ b/logo.png\n" +
		"diff --git a/before.py b/moved.py\n--- a/before.py\n+++ b/moved.py\n@@ -3 +3 @@\n-x\n+y\n"))
	if !d.adds("new.py", 1) || !d.adds("new.py", 2) || !d.adds("moved.py", 3) {
		t.Fatalf("added lines: %v", d.added)
	}
	if d.adds("old.py", 1) || len(d.added["logo.png"]) != 0 {
		t.Fatalf("unexpected added lines: %v", d.added)
	}
}
