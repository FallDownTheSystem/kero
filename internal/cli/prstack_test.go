package cli

import (
	"strings"
	"testing"

	"kero/internal/proto"
)

// A stack prints from its top down, the caller's pull request marked, and
// says what it needs: an update before a merge.
func TestStackText(t *testing.T) {
	s := proto.PRStack{Base: "main", Layers: []proto.PRLayer{
		{Number: 41, Title: "Read", Head: "read", State: "OPEN", MergeState: "CLEAN", Checks: "success"},
		{Number: 42, Title: "Show", Head: "show", State: "OPEN", MergeState: "BLOCKED"},
	}}
	got := stackText(s, 42)
	if strings.Index(got, "* #42 Show") != 0 || strings.Index(got, "  #41 Read") < 0 || !strings.Contains(got, "1 of 2 open") || strings.Contains(got, "update") {
		t.Errorf("stack\n%s", got)
	}
	s.Layers[1].Behind = true
	if got := stackText(s, 0); !strings.Contains(got, "kero pr stack update") || strings.Contains(got, "Ready to merge") {
		t.Errorf("behind\n%s", got)
	}
}
