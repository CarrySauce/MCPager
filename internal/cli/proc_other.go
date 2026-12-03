//go:build !unix

package cli

import "os/exec"

func setProcGroup(cmd *exec.Cmd) {}

func killCmd(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
