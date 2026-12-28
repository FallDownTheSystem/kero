package testenv

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestMain(m *testing.M) { Main(m) }

func TestPrintEnv(t *testing.T) {
	if os.Getenv("KERO_TEST_PRINT") == "" {
		t.Skip("run by TestMainIsolates")
	}
	t.Logf("home=%s socket=%s pane=%s", os.Getenv("KERO_HOME"), os.Getenv("KERO_SOCKET"), os.Getenv("KERO_PANE"))
}

// A run from a pane loses the pane's Kero; one a test starts keeps what
// the test gives it.
func TestMainIsolates(t *testing.T) {
	run := func(marker string) string {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestPrintEnv$", "-test.v")
		cmd.Env = append(os.Environ(), "KERO_TEST_PRINT=1", "KERO_HOME=given", "KERO_SOCKET=given", "KERO_PANE=given", isolated+"="+marker)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	if out := run(""); strings.Contains(out, "given") || !strings.Contains(out, "home=") {
		t.Errorf("a run from a pane has its environment: %s", out)
	}
	if out := run("1"); !strings.Contains(out, "home=given socket=given pane=given") {
		t.Errorf("a run by a test lost what it was given: %s", out)
	}
}
