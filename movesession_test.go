package main

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"kero/internal/proto"

	"kero/locales"
)

// A session's menu moves it, with its agent, to a worktree of its
// repository or to the main checkout, the one it works in checked; a
// session with no agent has nothing to move. Once it moved off the
// worktree kero made for it, the app asks whether that one goes.
func TestMoveToWorktree(t *testing.T) {
	a := testApp(t)
	const wt = "/tmp/.kero/worktrees/topic"
	moves := make(chan proto.HandoffParams, 2)
	lefts := make(chan proto.LeftParams, 2)
	cl, _ := projectClient(t, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "git.worktrees":
			return proto.GitWorktrees{Worktrees: []proto.GitWorktree{
				{Path: "/tmp", Branch: "main", Main: true}, {Path: wt, Branch: "topic"}, {Path: "/tmp/gone", Branch: "gone", Prunable: true}}}, nil
		case "worktree.handoff":
			var p proto.HandoffParams
			json.Unmarshal(raw, &p)
			moves <- p
			return proto.HandoffResult{Worktree: proto.Worktree{Path: wt, Branch: "topic", Main: "/tmp"}, Session: "s1", Pane: p.Pane}, nil
		case "worktree.left.check":
			return proto.WorktreeCheck{Worktree: proto.Worktree{Path: wt, Branch: "topic", Main: "/tmp"}, Merged: true}, nil
		case "worktree.left":
			var p proto.LeftParams
			json.Unmarshal(raw, &p)
			lefts <- p
			return true, nil
		}
		return nil, errors.New("no " + method + " in a test")
	})
	a.local().conn, a.local().cl = connReady, cl
	s := a.session("s1")
	s.Name = "mover"
	tt := ui.NewTester(a.view, 1100, 700)
	tt.Frame()
	menu := func() []string {
		t.Helper()
		r, ok := tt.Find("mover")
		if !ok || r.X > a.prefs.SidebarWidth {
			t.Fatalf("no sidebar row of the session at %v; texts %q", r, tt.Texts())
		}
		tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
		tt.Frame()
		return tt.Menu()
	}
	if got := menu(); !slices.Contains(got, locales.SessionMoveToWorktree()) {
		t.Fatalf("the menu is %q", got)
	}
	if err := tt.ChooseMenuItem(locales.SessionMoveToWorktree(), locales.MoveNewWorktree()); err == nil {
		t.Error("a session with no agent has worktrees to move to")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	s.Panes[1].Agent, s.Panes[1].Git = "claude", &proto.GitInfo{Root: "/tmp", Branch: "main"}
	// The menu lists the worktrees as it first opens, with none read yet.
	menu()
	if err := tt.ChooseMenuItem(locales.SessionMoveToWorktree(), locales.MoveMainCheckout("main")); err == nil {
		t.Error("moved to the checkout the session works in")
	}
	if err := tt.ChooseMenuItem(locales.SessionMoveToWorktree(), "gone"); err == nil {
		t.Error("moved to a worktree whose folder is gone")
	}
	if err := tt.ChooseMenuItem(locales.SessionMoveToWorktree(), "topic"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	select {
	case p := <-moves:
		if p.Pane != "b" || p.Branch != wt || p.Main {
			t.Errorf("moved with %+v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no move")
	}

	// In the worktree, the main checkout is the one to move to.
	s.Panes[1].Git = &proto.GitInfo{Root: wt, Branch: "topic", Linked: true}
	menu()
	if err := tt.ChooseMenuItem(locales.SessionMoveToWorktree(), locales.MoveMainCheckout("main")); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	select {
	case p := <-moves:
		if p.Pane != "b" || !p.Main {
			t.Errorf("moved to main with %+v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no move to main")
	}

	// A new worktree asks its branch first.
	menu()
	if err := tt.ChooseMenuItem(locales.SessionMoveToWorktree(), locales.MoveNewWorktree()); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, "the branch's question", func() bool { return a.side.git.ask != nil })
	a.side.git.ask.run("fix-login")
	select {
	case p := <-moves:
		if p.Pane != "b" || p.Branch != "fix-login" {
			t.Errorf("moved to a new worktree with %+v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no move to a new worktree")
	}
	a.side.git.ask = nil

	// The worktree it left: asked about once, and removed as answered.
	s.Left = &proto.Worktree{Path: wt, Branch: "topic", Main: "/tmp"}
	a.askLeftWorktrees()
	frameUntil(t, tt, "the question", func() bool { return a.confirm != nil && a.confirm.open })
	if a.confirm.title != locales.WorktreeLeftTitle("mover") || a.confirm.action != locales.WorktreeRemove() {
		t.Errorf("asked %q, %q", a.confirm.title, a.confirm.action)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	select {
	case p := <-lefts:
		if p.ID != "s1" || p.Path != wt || !p.Remove || p.Force {
			t.Errorf("answered %+v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no answer")
	}
	// Asked of it once: the session's state coming again asks nothing.
	a.confirm = nil
	a.askLeftWorktrees()
	for range 20 {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	if a.confirm != nil {
		t.Error("asked again")
	}
}
