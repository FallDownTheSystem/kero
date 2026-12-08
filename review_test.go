package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"kero/internal/git"
	"kero/internal/proto"
)

// A comment on lines of a diff shows under them, and in the review's band,
// whose Send to Agent pastes the comments as one prompt in the agent's
// pane, with the files, the lines and their text, then sends it.
func TestReview(t *testing.T) {
	a := testApp(t)
	sent := make(chan proto.AgentSendParams, 8)
	g, ix := gitDemo(a)
	ix.Staged = nil
	ix.Unstaged = []proto.GitFile{{Path: "b.go", Status: "modified", Added: 2, Removed: 1}}
	cl, _ := projectClient(t, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "git.index":
			return ix, nil
		case "git.file":
			return proto.GitText{Old: "package b\n\nfunc a() {}\n", New: "package b\n\nfunc b() {}\nfunc c() {}\n", Hash: "h"}, nil
		case "agent.send":
			var p proto.AgentSendParams
			json.Unmarshal(raw, &p)
			sent <- p
			return proto.AgentSendResult{ID: 1, To: p.To, State: "delivered"}, nil
		}
		return nil, errors.New("no " + method + " in a test")
	})
	a.local().cl = cl
	s := &a.st.Sessions[0]
	s.Panes[1].Agent, s.Panes[1].Status = "claude", proto.Idle
	a.toggleSide(sideChanges) // the tab, and the diffs in the viewer
	ch := &a.side.changes
	scope := changesScope(&s.Panes[0], git.BaseHead)
	ch.base, ch.scope, ch.stamp, ch.fetched = git.BaseHead, scope, gitStamp(g)+"|0", time.Now()
	ch.res = &proto.GitChanges{Root: g.Root, Files: ix.Unstaged}
	ch.indexes = map[string]*proto.GitIndex{scope: ix}
	key := fileKey(scope, baseUnstaged, "b.go")
	ch.collapsed = map[string]bool{key: false}

	tt := ui.NewTester(a.view, 1280, 720)
	var sf *sideFile
	for range 100 {
		tt.Frame()
		if sf = ch.files[key]; sf != nil && sf.d != nil && sf.d.OnGutterButton != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if sf == nil || sf.d == nil || sf.d.OnGutterButton == nil {
		t.Fatalf("the diff takes no comments; texts %q", tt.Texts())
	}

	// The lines selected around the line the gutter's button is on.
	sf.d.SetSelectedRanges([]editor.DiffLineRange{{Side: editor.DiffNew, Start: 2, End: 3}})
	sf.d.OnGutterButton(editor.DiffLineRange{Side: editor.DiffNew, Start: 3, End: 3})
	tt.Frame()
	tt.Frame()
	// The draft takes the keyboard as it opens, and keeps it as it is
	// typed in: Enter breaks its line, Ctrl+Enter adds it.
	tt.Type("Name these")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Type("after what they do")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	rv := a.reviewOf(a.local(), g.Root, false)
	if rv == nil || len(rv.comments) != 1 {
		t.Fatalf("review %+v; texts %q", rv, tt.Texts())
	}
	cm := rv.comments[0]
	if cm.start != 2 || cm.end != 3 || cm.code != "func b() {}\nfunc c() {}" || cm.text != "Name these\nafter what they do" || rv.draft != nil {
		t.Errorf("comment %+v", cm)
	}
	tt.Frame()
	if !tt.HasText("1 review comment") || !tt.HasText("b.go:3–4") || !tt.HasText("Name these\nafter what they do") {
		t.Errorf("no band, or no comment under its lines; texts %q", tt.Texts())
	}
	// The band is below the files, the comment it lists above it.
	band, _ := tt.Find("1 review comment")
	card, _ := tt.Find("Name these\nafter what they do")
	if band.Y <= card.Y+card.H {
		t.Errorf("the band at %v is above the comment at %v", band, card)
	}
	shot(t, tt, "review")

	// Escape drops a draft, and leaves the panel the keyboard.
	sf.d.OnGutterButton(editor.DiffLineRange{Side: editor.DiffNew, Start: 0, End: 0})
	tt.Frame()
	tt.Frame()
	tt.Type("never mind")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if rv.draft != nil || len(rv.comments) != 1 || !a.side.focused {
		t.Errorf("Escape left draft %+v, %d comments, the panel focused %v", rv.draft, len(rv.comments), a.side.focused)
	}

	if err := tt.Click("Send to Agent"); err != nil {
		t.Fatal(err)
	}
	next := func() proto.AgentSendParams {
		t.Helper()
		select {
		case p := <-sent:
			return p
		case <-time.After(2 * time.Second):
			t.Fatal("nothing sent")
		}
		return proto.AgentSendParams{}
	}
	p := next()
	for _, want := range []string{"1. b.go, lines 3-4:", "   > func b() {}\n   > func c() {}\n", "   Name these\n   after what they do\n"} {
		if !strings.Contains(p.Text, want) {
			t.Errorf("the prompt lacks %q:\n%s", want, p.Text)
		}
	}
	// kerod types it in once the agent is at its prompt (agent.send).
	if p.To != "b" || p.Mode != "push" {
		t.Errorf("sent to %q, %q", p.To, p.Mode)
	}
	for range 100 {
		tt.Frame()
		if len(rv.comments) == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(rv.comments) != 0 {
		t.Error("the comments sent stayed")
	}
}

// A change's Comment is on the lines selected of it, those added first,
// else on its new lines, else on those it removed.
func TestHunkLines(t *testing.T) {
	h := editor.DiffHunk{OldStart: 4, OldEnd: 6, NewStart: 4, NewEnd: 7}
	for _, c := range []struct {
		sel        []editor.DiffLineRange
		side       editor.DiffSide
		start, end int
	}{
		{nil, editor.DiffNew, 4, 6},
		{[]editor.DiffLineRange{{Side: editor.DiffOld, Start: 5, End: 9}}, editor.DiffOld, 5, 5},
		{[]editor.DiffLineRange{{Side: editor.DiffOld, Start: 4, End: 4}, {Side: editor.DiffNew, Start: 1, End: 5}}, editor.DiffNew, 4, 5},
		{[]editor.DiffLineRange{{Side: editor.DiffNew, Start: 9, End: 9}}, editor.DiffNew, 4, 6},
	} {
		side, start, end, ok := hunkLines(c.sel, h)
		if !ok || side != c.side || start != c.start || end != c.end {
			t.Errorf("%+v: %v %d-%d", c.sel, side, start, end)
		}
	}
	if side, start, end, _ := hunkLines(nil, editor.DiffHunk{OldStart: 2, OldEnd: 3, NewStart: 2, NewEnd: 2}); side != editor.DiffOld || start != 2 || end != 2 {
		t.Errorf("lines removed alone: %v %d-%d", side, start, end)
	}
}

// A patch's diff, of a file too large to show whole, has the hunks' lines
// alone: a file's line is its line of the patch's text, on either side,
// and back, and lines between the hunks or past them are none.
func TestPatchLines(t *testing.T) {
	sideOf := func(patch string) *sideFile {
		files, err := editor.ParsePatch("--- a/f\n+++ b/f\n" + patch)
		if err != nil || len(files) != 1 {
			t.Fatalf("%q: %v", patch, err)
		}
		sf := &sideFile{d: &editor.DiffState{}, patch: true}
		sf.d.SetPatch(files[0])
		sf.hunks = patchHunks(files[0])
		return sf
	}
	const N, O = editor.DiffNew, editor.DiffOld
	type at struct {
		side       editor.DiffSide
		file, text int // text -1: none
	}
	for _, c := range []struct {
		name  string
		patch string
		lines []at
	}{
		{"two hunks", "@@ -10,2 +10,3 @@\n x\n+y\n z\n@@ -21416,6 +21417,9 @@\n a\n b\n c\n-d\n+D1\n+D2\n+D3\n+D4\n e\n f\n", []at{
			{N, 9, 0}, {N, 11, 2}, {N, 12, -1}, {N, 8, -1}, // the first hunk's first and last lines, and around it
			{N, 21416, 3}, {N, 21419, 6}, {N, 21424, 11}, {N, 21425, -1}, // the second's
			{O, 9, 0}, {O, 10, 1}, {O, 11, -1}, {O, 21415, 2}, {O, 21418, 5}, {O, 21420, 7}, {O, 21421, -1},
		}},
		{"an added file", "@@ -0,0 +1,3 @@\n+a\n+b\n+c\n", []at{{N, 0, 0}, {N, 2, 2}, {N, 3, -1}, {O, 0, -1}}},
		{"a deleted file", "@@ -1,2 +0,0 @@\n-a\n-b\n", []at{{O, 0, 0}, {O, 1, 1}, {O, 2, -1}, {N, 0, -1}}},
	} {
		sf := sideOf(c.patch)
		for _, l := range c.lines {
			got, ok := sf.diffLine(l.side, l.file)
			if !ok {
				got = -1
			}
			if got != l.text {
				t.Errorf("%s: side %d, the file's line %d at %d, want %d", c.name, l.side, l.file, got, l.text)
			}
			if l.text >= 0 {
				if back := sf.fileLine(l.side, l.text); back != l.file {
					t.Errorf("%s: side %d, the text's line %d is the file's %d, want %d", c.name, l.side, l.text, back, l.file)
				}
			}
		}
	}
}

// A comment on a line the user expanded from among the unchanged ones
// opens under it, and shows there once kept.
func TestReviewExpandedLine(t *testing.T) {
	a := testApp(t)
	g, ix := gitDemo(a)
	ix.Staged = nil
	ix.Unstaged = []proto.GitFile{{Path: "b.go", Status: "modified", Added: 1, Removed: 1}}
	var lines []string
	for i := range 60 {
		lines = append(lines, "line "+itoa(i))
	}
	old := strings.Join(lines, "\n") + "\n"
	lines[1] = "changed"
	nw := strings.Join(lines, "\n") + "\n"
	cl, _ := projectClient(t, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "git.index":
			return ix, nil
		case "git.file":
			return proto.GitText{Old: old, New: nw, Hash: "h"}, nil
		}
		return nil, errors.New("no " + method + " in a test")
	})
	a.local().cl = cl
	s := &a.st.Sessions[0]
	a.toggleSide(sideChanges)
	ch := &a.side.changes
	scope := changesScope(&s.Panes[0], git.BaseHead)
	ch.base, ch.scope, ch.stamp, ch.fetched = git.BaseHead, scope, gitStamp(g)+"|0", time.Now()
	ch.res = &proto.GitChanges{Root: g.Root, Files: ix.Unstaged}
	ch.indexes = map[string]*proto.GitIndex{scope: ix}
	key := fileKey(scope, baseUnstaged, "b.go")
	ch.collapsed = map[string]bool{key: false}

	tt := ui.NewTester(a.view, 1280, 2400)
	var sf *sideFile
	for range 100 {
		tt.Frame()
		if sf = ch.files[key]; sf != nil && sf.d != nil && sf.d.OnGutterButton != nil && tt.HasText("56 unmodified lines") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	r, ok := tt.Find("56 unmodified lines")
	if !ok {
		t.Fatalf("no separator; texts %q", tt.Texts())
	}
	tt.ClickAt(r.X+17, r.Y+r.H/2)
	for range 20 {
		tt.Frame()
	}
	if tt.HasText("56 unmodified lines") || sf.d.ExpandUnchanged {
		t.Fatalf("not expanded by the separator; texts %q", tt.Texts())
	}
	sf.d.OnGutterButton(editor.DiffLineRange{Side: editor.DiffNew, Start: 40, End: 40})
	tt.Frame()
	if len(sf.d.Annotations) != 1 || sf.d.Annotations[0].Line != 40 {
		t.Fatalf("the draft under %+v", sf.d.Annotations)
	}
	tt.Frame()
	tt.Type("Why here?")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	rv := a.reviewOf(a.local(), g.Root, false)
	if rv == nil || len(rv.comments) != 1 || rv.comments[0].end != 40 {
		t.Fatalf("not kept: %+v", rv)
	}
	if len(sf.d.Annotations) != 1 || sf.d.Annotations[0].Line != 40 || !tt.HasText("Why here?") {
		t.Errorf("kept, under %+v; texts %q", sf.d.Annotations, tt.Texts())
	}
}
