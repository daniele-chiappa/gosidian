//go:build unix

package gitsync

import (
	"os/exec"
	"syscall"
)

// stopGroup runs c in a process group of its own and, when its context
// ends, kills the whole group: git and the helpers it started.
func stopGroup(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error {
		return syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
	}
}
