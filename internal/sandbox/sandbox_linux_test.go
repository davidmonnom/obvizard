package sandbox

import (
	"slices"
	"testing"
)

func TestHelperArgumentsSplitFoldersFromProgram(t *testing.T) {
	writable, program := helperArguments([]string{writableFlag, "/a", writableFlag, "/b", "/bin/claude", writableFlag, "-p"})
	if !slices.Equal(writable, []string{"/a", "/b"}) || !slices.Equal(program, []string{"/bin/claude", writableFlag, "-p"}) {
		t.Fatalf("writable = %q, program = %q", writable, program)
	}
	if writable, program := helperArguments([]string{"/bin/true"}); writable != nil || !slices.Equal(program, []string{"/bin/true"}) {
		t.Fatalf("writable = %q, program = %q", writable, program)
	}
}
