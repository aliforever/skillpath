//go:build !windows && !unix

package claudecli

import "os/exec"

// runTree runs cmd. On this platform only the direct child is killed
// when the context is cancelled.
func runTree(cmd *exec.Cmd) error { return cmd.Run() }
