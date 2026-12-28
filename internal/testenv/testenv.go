// Package testenv keeps tests away from the Kero of whoever runs them.
package testenv

import (
	"os"
	"testing"
)

// isolated is set for what the tests start.
const isolated = "KERO_TEST_ISOLATED"

// Main runs a package's tests, for its TestMain, with a Kero directory of
// their own. A shell in a Kero pane names its kerod and pane in the
// environment, and the directory's default is the installed Kero's: a test
// that connects would attach to the user's panes, resize them and give all
// of them its theme. A test binary that a test runs again, as for a kerod
// of its own, keeps the environment the test gives it.
func Main(m *testing.M) {
	if os.Getenv(isolated) != "" {
		os.Exit(m.Run())
	}
	os.Setenv(isolated, "1")
	home, err := os.MkdirTemp("", "kero-test")
	if err != nil {
		panic(err)
	}
	for _, k := range []string{"KERO_SOCKET", "KERO_PANE", "KERO_SESSION"} {
		os.Unsetenv(k)
	}
	os.Setenv("KERO_HOME", home)
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
