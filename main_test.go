package main

import (
	"os"
	"testing"

	"kero/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// The tests reach no Kero that runs: not the one of the pane they run in.
func TestAwayFromRunningKero(t *testing.T) {
	for _, k := range []string{"KERO_SOCKET", "KERO_PANE", "KERO_SESSION"} {
		if v := os.Getenv(k); v != "" {
			t.Errorf("%s is %q", k, v)
		}
	}
	if os.Getenv("KERO_HOME") == "" {
		t.Error("the tests use the installed Kero's directory")
	}
}
