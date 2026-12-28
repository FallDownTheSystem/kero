package git

import (
	"os/exec"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

// hide starts git without a console: kerod has none, and each run would
// open one.
func hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

// interrupt kills git, running, with what it started, as Windows sends no
// Ctrl+C to it: Git for Windows' git may be a launcher of the git that
// works, which would go on writing after its launcher is killed.
func interrupt(cmd *exec.Cmd) error {
	kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	hide(kill)
	if kill.Run() == nil {
		return nil
	}
	return cmd.Process.Kill()
}
