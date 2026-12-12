//go:build !windows

package plugin

import "os/exec"

func configureSubprocess(cmd *exec.Cmd) {
	_ = cmd
}
