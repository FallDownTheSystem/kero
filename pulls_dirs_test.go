package main

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
)

func sdkPulls() proto.PRList {
	return proto.PRList{
		Repos:  []proto.GitHubRepo{{Remote: "origin", Slug: "me/sdk", Owner: "me", URL: "https://github.com/me/sdk"}},
		Remote: "origin",
		PRs: []proto.PullRequest{{Number: 31, Title: "Speed up the client", URL: "https://github.com/me/sdk/pull/31",
			Author: "bob", Head: "fast", Base: "main"}},
	}
}

// recv waits for a call the fake kerod got, framing the tester meanwhile.
func recv[T any](t *testing.T, tt *ui.Tester, ch <-chan T, what string) T {
	t.Helper()
	for range 300 {
		select {
		case v := <-ch:
			return v
		default:
		}
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %s", what)
	var zero T
	return zero
}

// A project's additional directory lists its pull requests in a section
// of its own under the pane's, whose rows act on that directory's
// repository: its page, its actions and its review, but no review by the
// pane's agent, which works in another repository. A directory of the
// pane's repository shows no section.
func TestPullsAdditionalDirs(t *testing.T) {
	a := testApp(t)
	gitDemo(a)
	noBrowser(t)
	a.st.Projects[0].Dirs = []string{"/tmp/sdk", "/tmp/demo-copy"}
	views := make(chan proto.PRViewParams, 4)
	actions := make(chan proto.PRActionParams, 4)
	fetches := make(chan proto.PRFetchParams, 2)
	creates := make(chan proto.CreateParams, 2)
	starts := make(chan proto.PRReviewParams, 2)
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "pr.list":
			var p proto.PRListParams
			json.Unmarshal(raw, &p)
			if p.Dir == "/tmp/sdk" {
				return sdkPulls(), nil
			}
			return demoPulls(), nil // the pane's, and /tmp/demo-copy, a clone of it
		case "pr.view":
			var p proto.PRViewParams
			json.Unmarshal(raw, &p)
			views <- p
			return proto.PRView{PullRequest: sdkPulls().PRs[0], Repo: sdkPulls().Repos[0], State: "OPEN", Files: []proto.GitFile{}}, nil
		case "pr.action":
			var p proto.PRActionParams
			json.Unmarshal(raw, &p)
			if p.Op != "" {
				actions <- p
			}
			return proto.PRActionResult{}, nil
		case "pr.review":
			var p proto.PRReviewParams
			json.Unmarshal(raw, &p)
			if p.Op == "start" {
				starts <- p
			}
			return json.RawMessage("null"), nil
		case "pr.guide":
			return json.RawMessage("null"), nil
		case "pr.drafts", "pr.worktrees":
			return []any{}, nil
		case "pr.launch":
			// A kerod older than it.
			return nil, fmt.Errorf("unknown method %q", method)
		case "pr.fetch":
			var p proto.PRFetchParams
			json.Unmarshal(raw, &p)
			fetches <- p
			return proto.PRFetched{Branch: "review/pr-31", Base: "origin/fast"}, nil
		case "create":
			var p proto.CreateParams
			json.Unmarshal(raw, &p)
			creates <- p
			return proto.Session{ID: "s2", Project: p.Project, Panes: []proto.Pane{{ID: "r1"}}}, nil
		}
		return nil, nil
	})
	a.prefs.Side = sideReview
	tt := ui.NewTester(a.view, 1280, 720)
	frameUntil(t, tt, "both lists", func() bool { return tt.HasText("Fix the parser") && tt.HasText("Speed up the client") })
	tt.Frame()
	shot(t, tt, "pulls-dirs")
	wide := a.prefs.RightWidth
	a.prefs.RightWidth = 520
	tt.Frame()
	tt.Frame()
	shot(t, tt, "pulls-dirs-wide")
	a.prefs.RightWidth = wide
	tt.Frame()
	if !tt.HasText("me/sdk") {
		t.Errorf("no section header; texts %q", tt.Texts())
	}
	if n := countText(tt.Texts(), "Fix the parser"); n != 1 {
		t.Errorf("the pane's repository shows %d times", n)
	}

	// Its menu has no review by the pane's agent, and checks out in it.
	if err := tt.RightClick("Speed up the client"); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	for _, it := range menu {
		if it == "Review in Current Agent" {
			t.Errorf("menu %q offers the pane's agent", menu)
		}
	}
	if err := tt.ChooseMenuItem("Convert to Draft"); err != nil {
		t.Fatalf("%v; menu %q", err, menu)
	}
	// With no pane, kerod has the directory's repository alone to act on.
	if p := recv(t, tt, actions, "pr.action"); p.Dir != "/tmp/sdk" || p.Pane != "" || p.Number != 31 || p.Op != proto.PRActDraft {
		t.Errorf("action %+v", p)
	}

	// Review in New Worktree fetches in the directory, and starts the
	// session there, in the session's project: of a kerod with no
	// pr.launch, here, fetched first, then created.
	if err := tt.RightClick("Speed up the client"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Review in New Worktree"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	if err := tt.Click("Start Review"); err != nil {
		t.Fatalf("%v; texts %q", err, tt.Texts())
	}
	if p := recv(t, tt, fetches, "pr.fetch"); p.Dir != "/tmp/sdk" || p.Number != 31 {
		t.Errorf("fetched %+v", p)
	}
	if p := recv(t, tt, creates, "create"); p.Dir != "/tmp/sdk" || p.Project != "p1" || p.Worktree != "review/pr-31" {
		t.Errorf("created %+v", p)
	}
	if p := recv(t, tt, starts, "pr.review start"); p.Dir != "/tmp/sdk" || p.Pane != "" || p.Agent != "r1" || p.Number != 31 {
		t.Errorf("draft started %+v", p)
	}

	// Its page asks for it of the directory.
	if err := tt.Click("Speed up the client"); err != nil {
		t.Fatal(err)
	}
	if p := recv(t, tt, views, "pr.view"); p.Dir != "/tmp/sdk" || p.Number != 31 {
		t.Errorf("viewed %+v", p)
	}
	if g := a.side.pulls.page; g == nil || g.dir != "/tmp/sdk" {
		t.Errorf("page %+v", g)
	}
}

// The poll asks a project's additional directories too, and the
// notification of one of theirs opens its page of that directory.
func TestPullsPollAdditionalDir(t *testing.T) {
	a := testApp(t)
	gitDemo(a)
	a.st.Projects[0].Dir = "/tmp/demo"
	a.st.Projects[0].Dirs = []string{"/tmp/sdk"}
	a.set.PRNotify = "all"
	var click func()
	old := showNote
	showNote = func(o mygo.NotificationOptions, c func()) { click = c }
	t.Cleanup(func() { showNote = old })
	asked := make(chan string, 8)
	prs := []proto.PullRequest{}
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "pr.list":
			var p proto.PRListParams
			json.Unmarshal(raw, &p)
			asked <- p.Dir
			if p.Dir == "/tmp/sdk" {
				l := sdkPulls()
				l.PRs = prs
				return l, nil
			}
			return demoPulls(), nil
		case "pr.view":
			return proto.PRView{PullRequest: sdkPulls().PRs[0], Files: []proto.GitFile{}}, nil
		case "pr.review", "pr.guide":
			return json.RawMessage("null"), nil
		}
		return nil, nil
	})
	tt := ui.NewTester(a.view, 1280, 720)
	poll := func() []string {
		a.poll.last, a.poll.busy = time.Time{}, false
		a.pollPulls()
		var dirs []string
		for range 2 {
			select {
			case d := <-asked:
				dirs = append(dirs, d)
			case <-time.After(3 * time.Second):
				t.Fatalf("polled %q", dirs)
			}
		}
		frameUntil(t, tt, "the poll's end", func() bool { return !a.poll.busy })
		return dirs
	}
	if got := poll(); len(got) != 2 || got[1] != "/tmp/sdk" {
		t.Fatalf("polled %q", got)
	}
	prs = sdkPulls().PRs
	poll()
	if click == nil {
		t.Fatal("no notification of the additional directory's pull request")
	}
	click()
	frameUntil(t, tt, "the page", func() bool { return a.side.pulls.page != nil })
	if g := a.side.pulls.page; g == nil || g.dir != "/tmp/sdk" || g.pr.Number != 31 {
		t.Errorf("page %+v", g)
	}
}
