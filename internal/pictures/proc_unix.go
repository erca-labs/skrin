//go:build unix

package pictures

import (
	"os/exec"
	"syscall"
)

// ownGroup starts the child in its own process group and kills the whole
// group, so avifdec goes too when the child is stopped.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
