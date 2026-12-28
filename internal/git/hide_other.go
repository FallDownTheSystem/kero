//go:build !windows

package git

import (
	"os"
	"os/exec"
)

func hide(*exec.Cmd) {}

// interrupt has git, running, end as Ctrl+C does.
func interrupt(cmd *exec.Cmd) error {
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		return cmd.Process.Kill()
	}
	return nil
}
