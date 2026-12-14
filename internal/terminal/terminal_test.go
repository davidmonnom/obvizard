package terminal

import (
	"os/exec"
	"testing"
)

func TestLineQuotesEveryWord(t *testing.T) {
	line := Line("/tmp/it's here", []string{"/opt/claude", "--resume", "a b", "$(rm -rf ~)"})
	want := `cd '/tmp/it'\''s here' && '/opt/claude' '--resume' 'a b' '$(rm -rf ~)'`
	if line != want {
		t.Fatalf("line = %s, want %s", line, want)
	}
	// The shell reads the words back unchanged.
	output, err := exec.Command("/bin/sh", "-c", "printf '%s|' "+Quote("it's")+" "+Quote(`"$HOME"`)).Output()
	if err != nil || string(output) != `it's|"$HOME"|` {
		t.Fatalf("shell read %q, %v", output, err)
	}
}
