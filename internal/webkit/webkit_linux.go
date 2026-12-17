package webkit

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	// restrictionSetting is 1 when AppArmor refuses user namespaces to
	// programs without a profile that allows them, as on Ubuntu 23.10 and later.
	restrictionSetting = "/proc/sys/kernel/apparmor_restrict_unprivileged_userns"
	// sandboxDisabled is the variable with which WebKit runs without its sandbox.
	sandboxDisabled = "WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS"
	// instructions tell how to allow a build no package installed.
	instructions = "https://github.com/davidmonnom/obvizard/blob/main/CONTRIBUTING.md#run-it"
	probeTimeout = 10 * time.Second
)

func check() error {
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		// Without bubblewrap WebKit fails differently; nothing to explain here.
		return nil
	}
	return checkWith(restrictionSetting, bwrap)
}

// checkWith reports an error only when the AppArmor restriction is on and
// bubblewrap, run the way WebKit runs it, fails. Checking bubblewrap itself
// rather than the setting alone keeps working computers where a profile
// already allows it.
func checkWith(setting, bwrap string) error {
	if os.Getenv(sandboxDisabled) != "" {
		return nil
	}
	value, err := os.ReadFile(setting)
	if err != nil || strings.TrimSpace(string(value)) != "1" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	var output bytes.Buffer
	probe := exec.CommandContext(ctx, bwrap, "--unshare-user", "--ro-bind", "/", "/", "true")
	probe.Stdout = &output
	probe.Stderr = &output
	if err := probe.Run(); err == nil || ctx.Err() != nil {
		return nil
	}
	return fmt.Errorf(`Obvizard can't open its window: AppArmor stops WebKit, which draws it, from starting its sandbox.
%s
The Debian package allows it. For a build of your own, see %s`, strings.TrimSpace(output.String()), instructions)
}
