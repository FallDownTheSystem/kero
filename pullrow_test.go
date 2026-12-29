package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
)

// A pull request's chips say how it is reviewed: by how many, GitHub's
// decision in the color, and how the user's own review stands, amber once
// commits came after it.
func TestPRChips(t *testing.T) {
	col := chipColors{ok: ui.Hex("#000001"), bad: ui.Hex("#000002"), wait: ui.Hex("#000003"), muted: ui.Hex("#000004"), faint: ui.Hex("#000005")}
	names := map[ui.Color]string{col.ok: "ok", col.bad: "bad", col.wait: "wait", col.muted: "muted", col.faint: "faint"}
	for _, tc := range []struct {
		name   string
		pr     proto.PullRequest
		viewer string
		want   string
	}{
		{"nothing", proto.PullRequest{Review: "REVIEW_REQUIRED"}, "me", ""},
		{"approved by others", proto.PullRequest{Checks: "success", Review: "APPROVED",
			Reviewers: []proto.PRReviewer{{Login: "bob", State: "APPROVED"}, {Login: "cho", State: "COMMENTED"}}}, "me",
			"✓ Checks/ok, ✓ 2 reviews/ok"},
		{"the user among them, whatever the case", proto.PullRequest{Review: "CHANGES_REQUESTED",
			Reviewers: []proto.PRReviewer{{Login: "bob", State: "CHANGES_REQUESTED"}, {Login: "Me", State: "APPROVED"}}}, "me",
			"✕ 2 reviews/bad, You ✓/ok"},
		{"asked for changes, commits since", proto.PullRequest{Draft: true, Review: "CHANGES_REQUESTED",
			Reviewers: []proto.PRReviewer{{Login: "me", State: "CHANGES_REQUESTED", Outdated: true}}}, "me",
			"Draft/faint, ✕ 1 review/bad, You ✕+1/wait"},
		{"commented, commits since", proto.PullRequest{Reviewers: []proto.PRReviewer{{Login: "me", State: "COMMENTED", Outdated: true}}}, "me",
			"1 review/muted, You+2/wait"},
		{"another's outdated says nothing of the user's", proto.PullRequest{Reviewers: []proto.PRReviewer{{Login: "bob", State: "COMMENTED", Outdated: true}, {Login: "me", State: "COMMENTED"}}}, "me",
			"2 reviews/muted, You+1/muted"},
		{"dismissed counts for nothing", proto.PullRequest{Reviewers: []proto.PRReviewer{{Login: "me", State: "DISMISSED"}}}, "me", ""},
		{"no viewer known", proto.PullRequest{Reviewers: []proto.PRReviewer{{State: "APPROVED"}}}, "", "1 review/muted"},
		{"an older kerod's decision", proto.PullRequest{Review: "APPROVED"}, "", "Approved/ok"},
	} {
		var got []string
		for _, ch := range prChips(tc.pr, tc.viewer, col) {
			s := ch.text
			if len(ch.icons) > 0 {
				s += "+" + strconv.Itoa(len(ch.icons))
			}
			got = append(got, s+"/"+names[ch.col])
		}
		if s := strings.Join(got, ", "); s != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, s, tc.want)
		}
	}
	chips := prChips(proto.PullRequest{Reviewers: []proto.PRReviewer{{Login: "bob", State: "DISMISSED"}, {Login: "me", State: "APPROVED", Outdated: true}}}, "me", col)
	if chips[0].tip != "bob · Dismissed\nme · Approved" || chips[1].tip != "You approved. New commits since." {
		t.Errorf("tooltips %q, %q", chips[0].tip, chips[1].tip)
	}
}

// Dates read as how long ago for a week, then as the day, with the year
// when it is another.
func TestPRDates(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	at := func(s string) int64 {
		v, err := time.Parse("2006-01-02 15:04", s)
		if err != nil {
			t.Fatal(err)
		}
		return v.Unix()
	}
	for _, tc := range []struct{ created, updated, want string }{
		{"2026-12-28 09:00", "2026-12-28 12:00", "Created 3h ago · Updated now"},
		{"2026-12-21 12:01", "2026-12-28 11:15", "Created 6d ago · Updated 45m ago"},
		{"2026-12-21 12:00", "2026-12-27 12:00", "Created Dec 21 · Updated 1d ago"},
		{"2025-12-31 23:00", "2026-01-01 01:00", "Created Dec 31, 2025 · Updated Jan 1"},
	} {
		short, full := prDates(at(tc.created), at(tc.updated), now)
		if got := strings.Join(short, " · "); got != tc.want {
			t.Errorf("%s, %s: %q, want %q", tc.created, tc.updated, got, tc.want)
		}
		if got, want := strings.Join(full, "|"), "Created "+tc.created+"|Updated "+tc.updated; got != want {
			t.Errorf("in full %q, want %q", got, want)
		}
	}
	if short, _ := prDates(0, at("2026-12-28 09:00"), now); !slices.Equal(short, []string{"Updated 3h ago"}) {
		t.Errorf("with no creation: %q", short)
	}
}

// reviewsDemo is the Review view of a project with an additional
// directory, me/sdk, its pull requests in each state of review; asked
// gets each pr.worktrees and pr.worktree.remove call.
func reviewsDemo(t *testing.T) (a *App, asked chan proto.PRWorktreeRemoveParams) {
	a = testApp(t)
	gitDemo(a)
	noBrowser(t)
	a.st.Projects[0].Dirs = []string{"/tmp/sdk"}
	now := time.Now()
	ago := func(d time.Duration) int64 { return now.Add(-d).Unix() }
	const day = 24 * time.Hour
	by := func(rs ...string) (out []proto.PRReviewer) {
		for _, r := range rs {
			login, state, _ := strings.Cut(r, ":")
			state, old := strings.CutSuffix(state, "!")
			out = append(out, proto.PRReviewer{Login: login, State: state, Outdated: old})
		}
		return out
	}
	demo := demoPulls()
	demo.Viewer = "me"
	url := func(n int) string { return "https://github.com/me/demo/pull/" + strconv.Itoa(n) }
	demo.PRs = []proto.PullRequest{
		{Number: 7, Title: "Fix the parser", URL: url(7), Author: "ann", Head: "fix", Base: "main", Checks: "success", Review: "APPROVED",
			Created: ago(9 * day), Updated: ago(3 * time.Hour), Reviewers: by("bob:APPROVED", "cho:COMMENTED")},
		{Number: 12, Title: "Cache the tokenizer tables", URL: url(12), Author: "bob", Head: "cache-tables", Base: "main", Checks: "pending", Review: "CHANGES_REQUESTED",
			Created: ago(2 * day), Updated: ago(14 * time.Minute), Reviewers: by("me:CHANGES_REQUESTED!")},
		{Number: 15, Title: "Drop the legacy flag", URL: url(15), Author: "cho", Head: "drop-legacy", Base: "main", Checks: "success", Review: "APPROVED",
			Created: ago(28 * day), Updated: ago(2 * day), Reviewers: by("ann:APPROVED", "bob:COMMENTED", "me:APPROVED")},
		{Number: 18, Title: "New config loader", URL: url(18), Author: "dee", Head: "config-loader", Base: "main", Draft: true,
			Created: ago(5 * time.Hour), Updated: ago(time.Hour)},
		{Number: 9, Title: "Bump the dependencies", URL: url(9), Author: "eve", Head: "deps", Base: "main", Checks: "failure",
			Created: ago(400 * day), Updated: ago(390 * day), Reviewers: by("me:COMMENTED")},
	}
	sdk := sdkPulls()
	sdk.Viewer = "me"
	sdk.PRs[0].Created, sdk.PRs[0].Updated, sdk.PRs[0].Checks = ago(day), ago(40*time.Minute), "success"
	comments := func(by string, n int) (out []proto.PRDraftComment) {
		for i := range n {
			out = append(out, proto.PRDraftComment{ID: i + 1, Path: "parse.go", Side: "RIGHT", Line: 3, Body: "Comment " + strconv.Itoa(i+1), By: by})
		}
		return out
	}
	drafts := map[string][]proto.PRReviewDraft{"me/demo": {
		{Repo: "me/demo", Remote: "origin", Number: 7, Head: "h7", Agent: "r7", Session: "s7", Summary: "Two bugs.", Comments: comments("agent", 5)},
		{Repo: "me/demo", Remote: "origin", Number: 12, Head: "h12", Agent: "r12", Session: "s12", Comments: comments("agent", 3)},
		{Repo: "me/demo", Remote: "origin", Number: 9, Head: "h9", Comments: comments("user", 2)},
		{Repo: "me/demo", Remote: "origin", Number: 4, Title: "Try a streaming lexer", Head: "h4", Agent: "gone", Session: "gone", Comments: comments("agent", 2)},
	}, "me/sdk": {}}
	review := func(id string, slug string, n int, name, agent string, st proto.Status, message string, since time.Duration) {
		p := proto.Pane{ID: "r" + id[1:], Agent: agent, Dir: "/tmp/wt", Status: st, Message: message, Progress: -1, Since: now.Add(-since).UnixMilli()}
		a.st.Sessions = append(a.st.Sessions, proto.Session{ID: id, Project: "p1", Name: "#" + strconv.Itoa(n) + " " + name, Review: &proto.PRReviewRef{Slug: slug, Number: n},
			Worktree: &proto.Worktree{Path: "/tmp/wt/" + id, Branch: "review/pr-" + strconv.Itoa(n)}, Panes: []proto.Pane{p}})
	}
	review("s7", "me/demo", 7, "Fix the parser", "codex", proto.Idle, "Left 5 comments and a summary", 12*time.Minute)
	review("s12", "me/demo", 12, "Cache the tokenizer tables", "claude", proto.Working, "Reading internal/lex/table.go", 4*time.Minute)
	review("s31", "Me/SDK", 31, "Speed up the client", "claude", proto.Waiting, "Run the benchmarks too?", 2*time.Minute)
	asked = make(chan proto.PRWorktreeRemoveParams, 16)
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		var p struct {
			proto.PRWorktreeRemoveParams
			Slug   string
			Number int
			Op     string
		}
		json.Unmarshal(raw, &p)
		switch method {
		case "pr.list":
			if p.Dir != "" {
				return sdk, nil
			}
			return demo, nil
		case "pr.drafts":
			return drafts[p.Slug], nil
		case "pr.worktrees", "pr.worktree.remove":
			p.PRWorktreeRemoveParams.Path += "@" + method
			asked <- p.PRWorktreeRemoveParams
			if method == "pr.worktree.remove" {
				return true, nil
			}
			if p.Dir != "" {
				return []proto.ReviewWorktree{{Number: 31, Path: "/tmp/sdk/wt-31", Branch: "review/pr-31-2"}}, nil
			}
			return []proto.ReviewWorktree{{Number: 9, Path: "/tmp/demo/wt-9", Branch: "review/pr-9", Files: 3}}, nil
		case "pr.view":
			return proto.PRView{PullRequest: proto.PullRequest{Number: p.Number, Title: "PR " + strconv.Itoa(p.Number), Author: "x", Head: "h", Base: "main"},
				Repo: demo.Repos[0], State: "OPEN", HeadOID: "h" + strconv.Itoa(p.Number), MergeBase: "mb",
				Files: []proto.GitFile{{Path: "parse.go", Status: "modified", Added: 2, Removed: 1, From: "mb", To: "h"}}}, nil
		case "git.file":
			return proto.GitText{Old: "package parse\n\nfunc a() {}\n", New: "package parse\n\nfunc b() {}\nfunc c() {}\n", Hash: "h"}, nil
		case "pr.review":
			for _, dr := range drafts["me/demo"] {
				if dr.Number == p.Number {
					return dr, nil
				}
			}
			return json.RawMessage("null"), nil
		case "pr.guide":
			return json.RawMessage("null"), nil
		}
		return nil, nil
	})
	a.prefs.Side, a.prefs.SidebarHidden = sideReview, true
	return a, asked
}

// Each pull request's row has its review under it, an additional
// directory's as the pane's: the agents at it, the worktrees left, and
// the draft's comments; and a review of a pull request the list hasn't
// shows after the list.
func TestPullRows(t *testing.T) {
	a, asked := reviewsDemo(t)
	tt := ui.NewTester(a.view, 1280, 1100)
	ready := func() bool {
		return tt.HasText("Speed up the client") && tt.HasText("Fix the parser") && tt.HasText("Your Draft") && tt.HasText("Session closed · review/pr-31-2") &&
			tt.HasText("Session closed · review/pr-9 · 3 changed files")
	}
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		for _, width := range []float32{0, 420, 200} {
			a.prefs.RightWidth = width
			frameUntil(t, tt, "the rows", ready)
			tt.Advance(time.Second)
			tt.Frame()
			shot(t, tt, fmt.Sprintf("rows-%g-dark=%t", width, dark))
		}
	}
	a.prefs.RightWidth = 0
	tt.SetDark(false)
	tt.Frame()
	tt.Frame()
	for _, want := range []string{"✓ 2 reviews", "You ✕", "You ✓", "Created 5h ago\nUpdated 1h ago", "codex", "Left 5 comments and a summary", "Reviewing", "Reading internal/lex/table.go",
		"Run the benchmarks too?", "Not in this list", "Try a streaming lexer", "2 reviews ready"} {
		if !tt.HasText(want) {
			t.Errorf("no %q; texts %q", want, tt.Texts())
		}
	}
	// In the order of the rows: each agent under its own pull request.
	y := func(s string) float32 {
		r, ok := tt.Find(s)
		if !ok {
			t.Errorf("no %q", s)
		}
		return r.Y
	}
	order := []string{"Fix the parser", "codex", "Cache the tokenizer tables", "Reading internal/lex/table.go", "Drop the legacy flag", "Bump the dependencies",
		"Session closed · review/pr-9 · 3 changed files", "Not in this list", "Try a streaming lexer", "me/sdk", "Speed up the client", "Run the benchmarks too?", "Session closed · review/pr-31-2"}
	for i := 1; i < len(order); i++ {
		if y(order[i-1]) >= y(order[i]) {
			t.Errorf("%q isn't above %q", order[i-1], order[i])
		}
	}
	// The chips end at the right edge, beside the dates where they fit, on one
	// line or two, else under them.
	for _, tc := range []struct {
		width  float32
		beside bool
	}{{0, false}, {420, true}, {540, true}} {
		a.prefs.RightWidth = tc.width
		tt.Frame()
		tt.Frame()
		mid := func(r ui.Rect) float32 { return r.Y + r.H/2 }
		find := func(ok func(string) bool) ui.Rect {
			texts := tt.Texts()
			i := slices.IndexFunc(texts, ok)
			if i < 0 {
				t.Fatalf("at %g: texts %q", tc.width, texts)
			}
			r, _ := tt.Find(texts[i])
			return r
		}
		is := func(s string) func(string) bool { return func(x string) bool { return x == s } }
		dates := find(func(s string) bool { return strings.HasPrefix(s, "Created") && strings.HasSuffix(s, "Updated 2d ago") })
		you, count, line := find(is("You ✓")), find(is("✓ 3 reviews")), find(is("12m"))
		if got := mid(you) < dates.Y+dates.H; got != tc.beside || mid(you) < dates.Y {
			t.Errorf("at %g: You at %v, the dates at %v", tc.width, you, dates)
		}
		if d := line.X + line.W - (you.X + you.W) - chipPad; d < -1 || d > 1 || mid(count) != mid(you) {
			t.Errorf("at %g: You ends at %g, the row at %g", tc.width, you.X+you.W+chipPad, line.X+line.W)
		}
	}
	a.prefs.RightWidth = 0
	tt.Frame()
	tt.Frame()
	// Two rows alone have nothing under way, and offer Review.
	if texts := tt.Texts(); countText(texts[slices.Index(texts, "To Review")+1:], "Review") != 2*2 { // each its label and its text
		t.Errorf("Review not on two rows; texts %q", texts)
	}

	// The directory's worktrees were asked of it, with no pane, whose
	// repository is another; and one is removed from it.
	dirs := map[string]string{}
	for len(asked) > 0 {
		p := <-asked
		dirs[p.Dir] = p.Pane
	}
	if len(dirs) != 2 || dirs["/tmp/sdk"] != "" || dirs[""] != "a" {
		t.Errorf("worktrees asked of %q", dirs)
	}
	if err := tt.Click("Session closed · review/pr-31-2"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Remove Worktree…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	a.confirm.run()
	if p := recv(t, tt, asked, "pr.worktree.remove"); p.Dir != "/tmp/sdk" || p.Pane != "" || p.Path != "/tmp/sdk/wt-31@pr.worktree.remove" {
		t.Errorf("removed %+v", p)
	}
	a.confirm = nil
	tt.Frame()

	// The agent's line goes to its session.
	if err := tt.Click("Run the benchmarks too?"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selected != "s31" {
		t.Errorf("went to %q", a.selected)
	}
}

// A review whose worktree is on its way shows as under way, telling how far
// it is, whatever an earlier review left in the draft; one that couldn't
// start says why, and Try Again starts it again.
func TestPullRowLaunch(t *testing.T) {
	a, _ := reviewsDemo(t)
	tt := ui.NewTester(a.view, 1280, 1100)
	frameUntil(t, tt, "the rows", func() bool { return tt.HasText("2 reviews ready") })
	set := func(id string, l *proto.Launch, st proto.Status, message string) {
		s := a.session(id)
		s.Panes[0].Launch, s.Panes[0].Status, s.Panes[0].Message, s.Panes[0].Agent = l, st, message, ""
		s.Pane, s.Lead = s.Panes[0], s.Panes[0].ID
	}
	set("s7", &proto.Launch{Phase: proto.SetupRunning, Stage: proto.SetupCheckout}, proto.Working, "Updating files: 42%")
	set("s31", &proto.Launch{Phase: proto.SetupFailed, Stage: proto.SetupFetch, Error: "couldn't find remote ref fast"}, proto.Exited, "couldn't find remote ref fast")
	tt.Frame()
	tt.Frame()
	shot(t, tt, "rows-launch")
	for _, want := range []string{"Updating files: 42%", "couldn't find remote ref fast", "1 review ready"} {
		if !tt.HasText(want) {
			t.Errorf("no %q; texts %q", want, tt.Texts())
		}
	}
	if err := tt.RightClick("Updating files: 42%"); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(tt.Menu(), func(s string) bool { return strings.Contains(s, "Try Again") }) {
		t.Errorf("tries again what is on its way; menu %q", tt.Menu())
	}
	tt.Frame()
	restarted := make(chan proto.IDParams, 1)
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		if method != "restart" {
			return nil, nil
		}
		var p proto.IDParams
		json.Unmarshal(raw, &p)
		restarted <- p
		return true, nil
	})
	if err := tt.RightClick("couldn't find remote ref fast"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Try Again"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	if p := recv(t, tt, restarted, "restart"); p.ID != "r31" {
		t.Errorf("restarted %q", p.ID)
	}
}

// A click on a ready review's row, its comments line or the button above
// the list opens its comments; on another row, the page.
func TestPullRowClicks(t *testing.T) {
	a, _ := reviewsDemo(t)
	tt := ui.NewTester(a.view, 1280, 1100)
	frameUntil(t, tt, "the rows", func() bool { return tt.HasText("2 reviews ready") && tt.HasText("Session closed · review/pr-31-2") })
	click := func(what string) {
		t.Helper()
		if err := tt.Click(what); err != nil {
			t.Fatalf("%v; texts %q", err, tt.Texts())
		}
		tt.Frame()
	}
	at := func(what string, number int) {
		t.Helper()
		frameUntil(t, tt, what, func() bool {
			g := a.side.pulls.page
			return g != nil && g.pr.Number == number && g.tab == prFiles && g.at.draft == 1 && g.reveal == 0 && tt.HasText("Comment 1")
		})
	}
	// The next one ready, round: the list's, then the one it hasn't.
	click("2 reviews ready")
	at("the first ready review's comments", 7)
	shot(t, tt, "rows-open")
	click("2 reviews ready")
	at("the second's", 4)
	click("2 reviews ready")
	at("the first's again", 7)

	click("Drop the legacy flag")
	if g := a.side.pulls.page; g.pr.Number != 15 || g.tab != prConversation {
		t.Errorf("a row with no review opened #%d on %s", g.pr.Number, g.tab)
	}
	click("Cache the tokenizer tables")
	if g := a.side.pulls.page; g.pr.Number != 12 || g.tab != prConversation {
		t.Errorf("a row being reviewed opened #%d on %s", g.pr.Number, g.tab)
	}
	click("Reviewing")
	at("the comments so far", 12)
	click("Try a streaming lexer")
	at("the row's of one not listed", 4)
	click("Fix the parser")
	at("the ready row's", 7)
	// The page shown stays as it is, and goes back to the first comment.
	g := a.side.pulls.page
	a.jumpComment(g, 1)
	g.tab = prConversation
	click("Review Ready")
	at("the first comment again", 7)
	if a.side.pulls.page != g {
		t.Error("the page shown was loaded anew")
	}
	if err := tt.RightClick("Bump the dependencies"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Open Review Comments"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	at("the user's own draft's", 9)
}

// A review's comments open at the topmost one, wherever it has to show:
// under its line, above its file's diff, for one on the file or on lines
// the diff hasn't, or above the files, for one on a file the pull request
// doesn't change, or when the files didn't come.
func TestPROpenComments(t *testing.T) {
	var lines []string
	for i := range 80 {
		lines = append(lines, "line "+itoa(i))
	}
	old := strings.Join(lines, "\n") + "\n"
	lines[60] = "changed"
	nw := strings.Join(lines, "\n") + "\n"
	line := proto.PRDraftComment{ID: 1, Path: "b.go", Side: "RIGHT", Line: 61, Body: "On a line."}
	off := proto.PRDraftComment{ID: 2, Path: "b.go", Side: "RIGHT", Line: 5, Body: "Off the diff."}
	file := proto.PRDraftComment{ID: 3, Path: "b.go", File: true, Body: "On the file."}
	gone := proto.PRDraftComment{ID: 4, Path: "gone.go", Side: "RIGHT", Line: 90, Body: "On a file gone."}
	gone2 := proto.PRDraftComment{ID: 5, Path: "gone.go", Side: "RIGHT", Line: 2, Body: "On it too."}
	later := proto.PRDraftComment{ID: 6, Path: "c.go", Side: "RIGHT", Line: 61, Body: "On a later file."}
	for _, tc := range []struct {
		name     string
		comments []proto.PRDraftComment
		noFiles  bool
		slow     string // the answer that comes last
		first    string
	}{
		{"line", []proto.PRDraftComment{later, line}, false, "pr.view", "On a line."},
		{"file", []proto.PRDraftComment{line, file}, false, "pr.review", "On the file."},
		{"off the diff", []proto.PRDraftComment{off}, false, "pr.view", "Off the diff."},
		{"file gone", []proto.PRDraftComment{line, gone, gone2}, false, "pr.review", "On a file gone."},
		{"no files", []proto.PRDraftComment{line, later}, true, "pr.view", "On a line."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			gitDemo(a)
			noBrowser(t)
			dr := proto.PRReviewDraft{Repo: "me/demo", Remote: "origin", Number: 7, Head: "h1", Agent: "zz", Comments: tc.comments}
			var mu sync.Mutex
			answered := map[string]bool{}
			pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
				mu.Lock()
				defer mu.Unlock()
				if method == tc.slow {
					time.Sleep(100 * time.Millisecond)
				}
				answered[method] = true
				switch method {
				case "pr.drafts":
					return []proto.PRReviewDraft{dr}, nil
				case "pr.review":
					return dr, nil
				case "pr.view":
					v := proto.PRView{PullRequest: demoPulls().PRs[0], Repo: demoPulls().Repos[0], State: "OPEN", HeadOID: "h1", MergeBase: "mb"}
					for _, f := range []string{"a.go", "b.go", "c.go"} {
						v.Files = append(v.Files, proto.GitFile{Path: f, Status: "modified", Added: 1, Removed: 1, From: "mb", To: "h1"})
					}
					// A thread posted on an earlier file isn't the review's.
					v.LineComments = []proto.PRLineComment{{ID: 5, Path: "a.go", Body: "Posted.", Author: "cid", Side: "RIGHT", Line: 61}}
					if tc.noFiles {
						v.Files, v.FetchError = nil, "no network"
					}
					return v, nil
				case "git.file":
					return proto.GitText{Old: old, New: nw, Hash: "h"}, nil
				}
				return nil, nil
			})
			a.prefs.Side = sideReview
			tt := ui.NewTester(a.view, 1280, 720)
			frameUntil(t, tt, "the review", func() bool { _, ok := tt.Find("Review Ready"); return ok })
			if err := tt.Click("Review Ready"); err != nil {
				t.Fatal(err)
			}
			frameUntil(t, tt, "the comment", func() bool { return a.side.pulls.page.at.draft != 0 && tt.HasText(tc.first) })
			for range 40 {
				tt.Frame()
			}
			shot(t, tt, "open-comments-"+strings.ReplaceAll(tc.name, " ", "-"))
			g := a.side.pulls.page
			i := slices.IndexFunc(tc.comments, func(cm proto.PRDraftComment) bool { return cm.Body == tc.first })
			if g.tab != prFiles || g.at.draft != tc.comments[i].ID {
				t.Errorf("on %s, at %+v", g.tab, g.at)
			}
			r, ok := tt.Find(tc.first)
			if !ok || r.Y < g.view.Y || r.Y+r.H > g.view.Y+g.view.H {
				t.Errorf("%q at %v, the files at %v", tc.first, r, g.view)
			}
			for _, cm := range tc.comments {
				if !tc.noFiles && cm.Path != "gone.go" && a.fileCollapsed(prFileKey(g.res, cm.Path), proto.GitFile{}) {
					t.Errorf("%s stays folded", cm.Path)
				}
			}
		})
	}
}
