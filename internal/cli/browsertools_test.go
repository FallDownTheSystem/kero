package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"kero/internal/webmcp"
)

func TestBrowserToolsArguments(t *testing.T) {
	for _, args := range [][]string{nil, {"list", "x"}, {"call"}, {"call", ""}, {"call", "x", "{"}, {"call", "x", "null"}, {"call", "x", "[]"}, {"call", "x", "{}", "[]"}} {
		if _, err := browserToolsScript(args, nil, strings.NewReader(""), "", 0); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}

// The preload in every frame of a headless Chrome, and the tools script in
// the top document: testdata/webmcp_frames.mjs. KERO_TEST_CHROME names the
// browser where none is on PATH; on Windows, to run it with WebView2's
// engine, C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe.
func TestBrowserToolsFrames(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	chrome := os.Getenv("KERO_TEST_CHROME")
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser", "chrome"} {
		if chrome == "" {
			chrome, _ = exec.LookPath(name)
		}
	}
	if chrome == "" {
		t.Skip("no Chrome; set KERO_TEST_CHROME")
	}
	list, err := browserToolsScript([]string{"list"}, nil, nil, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := json.Marshal(map[string]string{
		"chrome": chrome, "toolsJS": browserToolsJS, "listScript": list,
		// For bridgeScript and consoleScript, which only the top document runs.
		"preload": webmcp.Preload("window.kero = {}; window.__keroConsole = [];"),
	})
	cmd := exec.Command(node, "testdata/webmcp_frames.mjs")
	cmd.Stdin = bytes.NewReader(cfg)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if s := string(out); strings.HasPrefix(s, "SKIP: ") {
		t.Skip(strings.TrimSpace(strings.TrimPrefix(s, "SKIP: ")))
	} else if !strings.Contains(s, "PASS") {
		t.Fatalf("no PASS: %s", s)
	}
}
