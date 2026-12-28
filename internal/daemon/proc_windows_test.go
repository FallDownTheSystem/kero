package daemon

import (
	"os"
	"os/exec"
	"testing"
)

// A process started after the shared snapshot has its parent still, as a
// hook that calls as it starts.
func TestProcParentOfNewProcess(t *testing.T) {
	for range 5 {
		processesWithin(0)
		cmd := exec.Command("ping", "-n", "30", "127.0.0.1")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		got := procParent(cmd.Process.Pid)
		cmd.Process.Kill()
		cmd.Wait()
		if got != os.Getpid() {
			t.Fatalf("parent %d, want %d", got, os.Getpid())
		}
	}
}
