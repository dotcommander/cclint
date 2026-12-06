//go:build unix

package git

import (
	"os/exec"
	"syscall"
	"time"
)

// configureGitProcessGroup isolates git into its own process group so deadline
// cancellation tears down any child helpers holding stdout/stderr pipes open.
func configureGitProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = time.Second
}
