//go:build !unix

package git

import (
	"os/exec"
	"time"
)

func configureGitProcessGroup(cmd *exec.Cmd) {
	cmd.WaitDelay = time.Second
}
