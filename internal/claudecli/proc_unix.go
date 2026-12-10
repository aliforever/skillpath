//go:build unix

package claudecli

import (
	"os/exec"
	"syscall"
)

// runTree runs cmd so that every process it starts ends with the call:
// when the context is cancelled, and when cmd itself exits. Killing only
// the direct child would let a grandchild keep working, and keep the
// output pipes open, after the caller has moved on.
//
// The processes share a process group of their own, which is killed as
// a whole.
func runTree(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	killGroup := func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Cancel = killGroup
	if err := cmd.Start(); err != nil {
		return err
	}
	defer killGroup() // whatever the child left running
	return cmd.Wait()
}
