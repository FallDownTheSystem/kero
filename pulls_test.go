package main

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"kero/internal/commitmsg"
	"kero/internal/github"
	"kero/internal/proto"
	"kero/internal/settings"
)

// pullsCalls makes the local host a kerod that answers the Review view's
// calls as handle does, else as one with no pull requests.
func pullsCalls(t *testing.T, a *App, handle func(method string, raw json.RawMessage) (any, error)) {
	t.Helper()
	cl, _ := projectClient(t, func(method string, raw json.RawMessage) (any, error) {
		if v, err := handle(method, raw); v != nil || err != nil {
			return v, err
		}
		if method == "pr.list" {
			return demoPulls(), nil
		}
		return nil, errors.New("no " + method + " in a test")
	})
	a.local().cl = cl
}

func demoPulls() proto.PRList {
	return proto.PRList{
		Repos:  []proto.GitHubRepo{{Remote: "origin", Slug: "me/demo", Owner: "me", URL: "https://github.com/me/demo"}},
		Remote: "origin",
		PRs: []proto.PullRequest{{Number: 7, Title: "Fix the parser", Body: "Fixes KERO-12.", URL: "https://github.com/me/demo/pull/7",
			Author: "ann", Head: "fix", Base: "main", Checks: "success", Review: "APPROVED"}},
	}
}

// frameUntil frames the tester until ok, or fails.
func frameUntil(t *testing.T, tt *ui.Tester, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		tt.Frame()
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %s; texts %q", what, tt.Texts())
}

func noBrowser(t *testing.T) <-chan string {
	opened := make(chan string, 4)
	old := openURL
	openURL = func(u string) { opened <- u }
	t.Cleanup(func() { openURL = old })
	return opened
}

// A list the tab comes back to shows as last fetched while it is fetched
// anew; a refresh that fails leaves it as it was.
func TestPullsKeepList(t *testing.T) {
	a := testApp(t)
	gitDemo(a)
	hold := make(chan struct{})
	release := sync.OnceFunc(func() { close(hold) })
	var mu sync.Mutex
	calls := 0
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		if method != "pr.list" {
			return nil, nil
		}
		var p proto.PRListParams
		json.Unmarshal(raw, &p)
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		switch {
		case p.Filter == github.FilterMine:
			return proto.PRList{Repos: demoPulls().Repos, Remote: "origin"}, nil
		case n > 1:
			<-hold
			return nil, errors.New("gh: rate limited")
		}
		return demoPulls(), nil
	})
	// After the fake kerod's own, which waits for its calls.
	t.Cleanup(release)
	a.prefs.Side = sideReview
	tt := ui.NewTester(a.view, 1280, 720)
	frameUntil(t, tt, "list", func() bool { return tt.HasText("Fix the parser") })
	ps := &a.side.pulls
	ps.filter = github.FilterMine
	frameUntil(t, tt, "mine", func() bool { return !ps.busy && !tt.HasText("Fix the parser") })
	ps.filter = github.FilterAll
	tt.Frame()
	if !ps.busy || !tt.HasText("Fix the parser") {
		t.Fatalf("busy %v; texts %q", ps.busy, tt.Texts())
	}
	release()
	frameUntil(t, tt, "the failed refresh", func() bool { return !ps.busy })
	tt.Frame()
	shot(t, tt, "pulls-kept")
	if !tt.HasText("Fix the parser") || !tt.HasText("gh: rate limited") {
		t.Errorf("texts %q", tt.Texts())
	}
}

// A pull request's Review, from its menu, fetches its branch as its dialog
// opens, and launches the repository's review agent in a session of a new
// worktree of it, marked as the pull request's review, with the
// repository's prompt, filled in, as its argument; the pull request's row
// shows the session, and goes to it.
func TestPullsReview(t *testing.T) {
	a := testApp(t)
	gitDemo(a)
	noBrowser(t)
	a.set.Reviews = map[string]settings.ReviewSetup{"me/demo": {Command: "codex --full-auto", Prompt: "/code-review {ticket} #{number} of {branch} by {author}"}}
	fetches := make(chan proto.PRFetchParams, 2)
	launches := make(chan proto.PRLaunchParams, 2)
	sends := make(chan proto.SendParams, 4)
	starts := make(chan proto.PRReviewParams, 2)
	var mu sync.Mutex
	var drafts []proto.PRReviewDraft
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "pr.drafts":
			mu.Lock()
			defer mu.Unlock()
			return append([]proto.PRReviewDraft{}, drafts...), nil
		case "pr.review":
			var p proto.PRReviewParams
			json.Unmarshal(raw, &p)
			if p.Op == "start" {
				starts <- p
			}
			return proto.PRReviewDraft{Repo: "me/demo", Number: 7, Comments: []proto.PRDraftComment{}}, nil
		case "pr.fetch":
			var p proto.PRFetchParams
			json.Unmarshal(raw, &p)
			fetches <- p
			return proto.PRFetched{Branch: "review/pr-7", Base: "origin/fix", PushRemote: "origin", PushBranch: "fix"}, nil
		case "pr.launch":
			var p proto.PRLaunchParams
			json.Unmarshal(raw, &p)
			launches <- p
			return proto.Session{ID: "s2", Project: "p1", Name: "#7", Review: p.Create.Review,
				Worktree: &proto.Worktree{Path: "/tmp/demo/.kero/worktrees/review-pr-7", Branch: "review/pr-7", Main: "/tmp/demo"},
				Pane:     proto.Pane{Status: proto.Working, Progress: -1},
				Panes:    []proto.Pane{{ID: "r1", Dir: "/tmp/demo-fix", Status: proto.Working, Progress: -1}}}, nil
		case "send":
			var p proto.SendParams
			json.Unmarshal(raw, &p)
			sends <- p
			return true, nil
		}
		return nil, nil
	})
	a.prefs.Side = sideReview
	tt := ui.NewTester(a.view, 1280, 720)
	frameUntil(t, tt, "pull request", func() bool { return tt.HasText("Fix the parser") })
	for _, want := range []string{"#7", "Approved"} {
		if !tt.HasText(want) {
			t.Errorf("no %q; texts %q", want, tt.Texts())
		}
	}
	shot(t, tt, "pulls")

	if err := tt.RightClick("Fix the parser"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Review in New Worktree"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	w := a.prReview
	if w == nil || w.mode != reviewWorktree {
		t.Fatalf("review asked %+v", w)
	}
	if want := "/code-review KERO-12 #7 of fix by ann"; w.prompt != want {
		t.Errorf("prompt %q, want %q", w.prompt, want)
	}
	tt.Frame()
	shot(t, tt, "pulls-review")
	if p := recv(t, tt, fetches, "pr.fetch as the dialog opened"); p.Number != 7 || p.Head != "fix" || p.Remote != "origin" || p.CrossRepo {
		t.Errorf("fetched %+v", p)
	}
	if err := tt.Click("Start Review"); err != nil {
		t.Fatalf("%v; texts %q", err, tt.Texts())
	}
	lp := recv(t, tt, launches, "pr.launch")
	cp := lp.Create
	if cp.Dir != "/tmp/demo" || cp.Project != "p1" || lp.Fetch.Number != 7 || lp.Fetch.Head != "fix" || lp.Fetch.Remote != "origin" {
		t.Fatalf("launched %+v", lp)
	}
	// The agent starts on the prompt, its last argument, and the session
	// is the pull request's review.
	if want := []string{"codex", "--full-auto", "/code-review KERO-12 #7 of fix by ann"}; !slices.Equal(cp.Command, want) {
		t.Errorf("command %q, want %q", cp.Command, want)
	}
	if cp.Review == nil || cp.Review.Slug != "me/demo" || cp.Review.Number != 7 {
		t.Errorf("review %+v", cp.Review)
	}
	select {
	case p := <-starts:
		if p.Agent != "r1" || p.Number != 7 || p.Remote != "origin" {
			t.Errorf("draft started %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no draft review started for the agent")
	}
	// The review works in the background: the user stays on the list.
	if a.selected != "s1" || a.side.pulls.page != nil {
		t.Errorf("went to session %q, page %+v", a.selected, a.side.pulls.page)
	}
	if _, ok := tt.Find("Reviewing"); ok {
		t.Errorf("a pull request with no draft shows a draft; texts %q", tt.Texts())
	}
	// As the agent writes its draft, kerod says so, and the list marks the
	// pull request: Reviewing while the agent works, with its comments.
	mu.Lock()
	drafts = []proto.PRReviewDraft{{Repo: "me/demo", Remote: "origin", Number: 7, Agent: "r1",
		Comments: []proto.PRDraftComment{{ID: 1, Path: "a.go", Line: 1, Body: "x", By: "agent"}, {ID: 2, Path: "a.go", Line: 2, Body: "y", By: "agent"}}}}
	mu.Unlock()
	a.event(a.local(), a.local().cl, proto.Message{Event: "review", Review: &proto.PRReviewRef{Slug: "Me/Demo", Number: 7}})
	frameUntil(t, tt, "the draft's comments", func() bool { _, ok := tt.Find("Reviewing"); return ok })
	shot(t, tt, "pulls-reviewing")

	// The review session shows under its pull request, over the comments.
	for _, want := range []string{"Agent", "review/pr-7", "2"} {
		if !tt.HasText(want) {
			t.Errorf("no %q; texts %q", want, tt.Texts())
		}
	}
	// Kero types nothing: the prompt went as the agent's argument.
	tt.Advance(3 * time.Second)
	tt.Frame()
	if len(sends) > 0 {
		t.Fatal("the prompt was typed into the agent")
	}
	// The agent idle, the review is ready.
	for _, p := range []*proto.Pane{a.paneByID("r1"), &a.session("s2").Pane} {
		p.Agent, p.Status, p.Activity = "codex", proto.Idle, time.Now().UnixMilli()
	}
	frameUntil(t, tt, "Review Ready", func() bool { _, ok := tt.Find("Review Ready"); return ok })
	shot(t, tt, "pulls-ready")

	// Its comments all deleted, the pull request is in review no more.
	mu.Lock()
	drafts[0].Comments = nil
	mu.Unlock()
	a.event(a.local(), a.local().cl, proto.Message{Event: "review", Review: &proto.PRReviewRef{Slug: "me/demo", Number: 7}})
	frameUntil(t, tt, "Review back", func() bool { _, ok := tt.Find("Review Ready"); return !ok })
	if err := tt.Click("codex"); err != nil {
		t.Fatalf("%v; texts %q", err, tt.Texts())
	}
	tt.Frame()
	if a.selected != "s2" {
		t.Errorf("the agent's line went to %q", a.selected)
	}
	// Its session gone, Review is back on the row.
	a.st.Sessions = slices.DeleteFunc(a.st.Sessions, func(s proto.Session) bool { return s.ID == "s2" })
	a.selectSession("s1")
	frameUntil(t, tt, "Review back", func() bool { _, ok := tt.Find("codex"); return !ok })
	if _, ok := tt.Find("Review"); !ok {
		t.Errorf("no Review; texts %q", tt.Texts())
	}
}

// A review's command takes its prompt as one argument, in place of
// {prompt}, else last, whatever quotes and newlines the prompt has; the
// pull request's placeholders fill the command's words in.
func TestReviewArgs(t *testing.T) {
	pr := proto.PullRequest{Number: 7, Title: "Fix the \"parser\"", Head: "fix", Base: "main", Author: "ann"}
	prompt := "Review #7, \"Fix the parser\".\n\nThen don't post."
	for _, tc := range []struct {
		command string
		want    []string
	}{
		{"", []string{"claude", prompt}},
		{"claude", []string{"claude", prompt}},
		{"cc --model opus", []string{"cc", "--model", "opus", prompt}},
		{`codex exec "{prompt}" --full-auto`, []string{"codex", "exec", prompt, "--full-auto"}},
		{"agent --prompt={prompt}", []string{"agent", "--prompt=" + prompt}},
		{`claude -n "PR {number} by {author}" --`, []string{"claude", "-n", "PR 7 by ann", "--", prompt}},
		{"claude --title {title}", []string{"claude", "--title", "Fix the \"parser\"", prompt}},
		{"agy --mode plan", []string{"agy", "--mode", "plan", "--prompt-interactive", prompt}},
		{"opencode", []string{"opencode", "--prompt", prompt}},
	} {
		if got := reviewArgs(tc.command, prompt, pr, ""); !slices.Equal(got, tc.want) {
			t.Errorf("reviewArgs(%q) = %q, want %q", tc.command, got, tc.want)
		}
	}
}

// A repository's setup keeps its command and prompts by its slug: a
// prompt left as all repositories' as none, which follows the settings',
// the settings' else Kero's own.
func TestPullsReviewSetup(t *testing.T) {
	a := testApp(t)
	a.set.CommitMessagePrompt, a.set.ReviewPrompt = "All repos' commits.", "Review #{number}."
	tt := ui.NewTester(a.view, 1280, 720)
	a.openReviewSetup("Me/Demo")
	tt.Frame()
	if !tt.HasText("Repository Setup for Me/Demo") {
		t.Fatalf("no setup; texts %q", tt.Texts())
	}
	shot(t, tt, "repo-setup")
	// Kero's own prompts, the longest, keep the buttons in the window.
	a.set.ReviewPrompt = ""
	a.openReviewSetup("Me/Demo")
	for range 5 {
		tt.Frame()
	}
	if r, ok := tt.Find("Save"); !ok || r.Y+r.H > 720 {
		t.Errorf("Save at %v, %v", r, ok)
	}
	shot(t, tt, "repo-setup-defaults")
	a.set.ReviewPrompt = "Review #{number}."
	a.openReviewSetup("Me/Demo")
	tt.Frame()
	if w := a.prSetup; w.prompts != [3]string{"Review #{number}.", "All repos' commits.", commitmsg.DefaultPRPrompt} {
		t.Errorf("the setup starts from %q", w.prompts)
	}
	a.prSetup.command = "codex"
	a.prSetup.prompts[2] = "Demo's pull requests."
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if r := a.set.Reviews["me/demo"]; r != (settings.ReviewSetup{Command: "codex", PRPrompt: "Demo's pull requests."}) {
		t.Errorf("kept %+v", r)
	}
	if r := a.reviewSetup("me/demo"); r.Prompt != "Review #{number}." {
		t.Errorf("the review asks %q, not the setting's prompt", r.Prompt)
	}
	if got := a.repoPrompts(func(r settings.ReviewSetup) string { return r.PRPrompt }); len(got) != 1 || got["me/demo"] != "Demo's pull requests." {
		t.Errorf("pull requests' prompts sent %v", got)
	}
	if got := a.repoPrompts(func(r settings.ReviewSetup) string { return r.CommitPrompt }); got != nil {
		t.Errorf("commits' prompts sent %v", got)
	}

	a.openReviewSetup("me/demo")
	a.prSetup.command, a.prSetup.prompts[2] = "", commitmsg.DefaultPRPrompt
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := a.set.Reviews["me/demo"]; ok {
		t.Errorf("a setup of defaults stays: %+v", a.set.Reviews)
	}
}

// New Pull Request shows what the branch brings, its one commit's subject
// as the title; Create pushes the commit the push remote hasn't, then
// makes the pull request and opens it; Show on GitHub opens GitHub's page
// that makes it.
func TestPRForm(t *testing.T) {
	a := testApp(t)
	g, _ := gitDemo(a)
	g.Branch = "feature"
	opened := noBrowser(t)
	ops := make(chan proto.GitOpParams, 2)
	creates := make(chan proto.PRCreateParams, 2)
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "pr.draft":
			d := proto.PRDraft{Repos: demoPulls().Repos, Remote: "origin", Base: "main", Head: "feature", HeadOwner: "me", PushRemote: "origin", MergeBase: "mb",
				Commits:  []proto.GitCommit{{Hash: "abc1234567", Author: "me", Subject: "Add the parser"}},
				Files:    []proto.GitFile{{Path: "parse.go", Status: "added", Added: 3}},
				Unpushed: 1, Uncommitted: 2}
			return d, nil
		case "git.branches":
			return proto.GitBranches{Branches: []proto.GitBranch{{Name: "feature", Current: true}, {Name: "origin/main", Remote: true}, {Name: "origin/dev", Remote: true}}}, nil
		case "git.file":
			return proto.GitText{New: "package parse\n", Hash: "h"}, nil
		case "git.op":
			var p proto.GitOpParams
			json.Unmarshal(raw, &p)
			ops <- p
			return proto.GitOpResult{}, nil
		case "pr.create":
			var p proto.PRCreateParams
			json.Unmarshal(raw, &p)
			creates <- p
			if p.Show {
				return proto.PRCreated{URL: "https://github.com/me/demo/compare/main...feature"}, nil
			}
			return proto.PRCreated{URL: "https://github.com/me/demo/pull/8"}, nil
		}
		return nil, nil
	})
	a.prefs.Side = sideReview
	tt := ui.NewTester(a.view, 1280, 720)
	frameUntil(t, tt, "list", func() bool { return tt.HasText("Fix the parser") })
	if err := tt.Click("New Pull Request"); err != nil {
		t.Fatal(err)
	}
	f := a.side.pulls.form
	frameUntil(t, tt, "draft", func() bool { return f.draft != nil })
	if f.title != "Add the parser" {
		t.Errorf("title %q", f.title)
	}
	if len(f.branches) != 2 || f.branches[0].name != "main" {
		t.Errorf("branches %v", f.branches)
	}
	for _, want := range []string{"origin/main", "1 commit", "1 file changed", "parse.go", "1 commit isn't on origin", "2 uncommitted files"} {
		if !tt.HasText(want) {
			t.Errorf("no %q; texts %q", want, tt.Texts())
		}
	}
	if err := tt.Click("parse.go"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, "diff", func() bool { sf := f.files["parse.go"]; return sf != nil && sf.d != nil })
	tt.Frame()
	shot(t, tt, "pr-form")

	if err := tt.Click("More Ways to Create"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Show on GitHub"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	if p := nextOp(t, ops); p.Op != "push" {
		t.Errorf("op %+v", p)
	}
	frameUntil(t, tt, "compare page", func() bool { return len(opened) > 0 })
	if u := <-opened; u != "https://github.com/me/demo/compare/main...feature" {
		t.Errorf("opened %q", u)
	}
	if p := <-creates; !p.Show || p.Title != "Add the parser" || p.Base != "main" || p.Remote != "origin" {
		t.Errorf("show %+v", p)
	}
	if a.side.pulls.form != f {
		t.Fatal("Show on GitHub closed the form")
	}

	f.body = "Parses."
	if err := tt.Click("Create Pull Request"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, "pull request", func() bool { return len(opened) > 0 })
	if len(ops) > 0 {
		t.Error("pushed again what was pushed")
	}
	if u := <-opened; u != "https://github.com/me/demo/pull/8" {
		t.Errorf("opened %q", u)
	}
	if p := <-creates; p.Show || p.Draft || p.Title != "Add the parser" || p.Body != "Parses." {
		t.Errorf("created %+v", p)
	}
	tt.Frame()
	if a.side.pulls.form != nil {
		t.Error("the form stays after its pull request is made")
	}
}

// A click on a pull request shows its page: its state, its description,
// how each reviewer's review stands, its checks and its conversation; its
// Files tab, its diffs with their threads of comments under their lines.
// Its files open from the worktree that has it checked out, and only then.
// copilotBadge is the badge of severity Copilot starts its comments with.
const copilotBadge = `<picture><source media="(prefers-color-scheme: dark)" srcset="https://github.githubassets.com/static/images/icons/copilot-code-review/high-v2-dark.svg"><img src="https://github.githubassets.com/static/images/icons/copilot-code-review/high-v2-light.png" alt="High severity" width="62" height="18" align="texttop"></picture>`

func TestPRPage(t *testing.T) {
	a := testApp(t)
	gitDemo(a)
	noBrowser(t)
	view := proto.PRView{
		PullRequest: demoPulls().PRs[0], Repo: demoPulls().Repos[0], State: "OPEN", HeadOID: "h1", Additions: 2, Deletions: 1, Labels: []string{"bug"},
		Requested: []string{"bob"},
		Reviews: []proto.PRReview{
			{Author: "cid", State: "CHANGES_REQUESTED", Body: "Needs a test.", Submitted: 100},
			{Author: "cid", State: "COMMENTED", Body: "", Submitted: 200},
			{Author: "dee", State: "APPROVED", Submitted: 300},
		},
		Comments: []proto.PRComment{{Author: "eve", Body: "Looks **good**.\n\n<!-- bot -->\n<details><summary>Bot notes</summary>\n<ul><li>hidden &amp; shown</li></ul></details>", Created: 150},
			{Author: "copilot", Body: copilotBadge + " Return no fallback · New", Created: 160}},
		CheckRuns: []proto.PRCheck{{Name: "build", Workflow: "CI", State: "success"}, {Name: "lint", State: "failure", URL: "https://ci/lint"}},
		LineComments: []proto.PRLineComment{
			{ID: 1, Path: "parse.go", Body: "Off by one?", Author: "cid", Side: "RIGHT", Line: 2},
			{ID: 2, ReplyTo: 1, Path: "parse.go", Body: "Fixed.", Author: "ann", Side: "RIGHT", Line: 2},
			{ID: 3, Path: "parse.go", Body: "Old note", Author: "cid", Side: "RIGHT", OriginalLine: 9},
			{ID: 4, Path: "parse.go", Body: copilotBadge + " Guard the index", Author: "copilot", Side: "RIGHT", OriginalLine: 7},
		},
		MergeBase: "mb",
		Files:     []proto.GitFile{{Path: "parse.go", Status: "modified", Added: 2, Removed: 1, From: "mb", To: "h1"}},
	}
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "pr.view":
			return view, nil
		case "git.file":
			return proto.GitText{Old: "package parse\n\nfunc a() {}\n", New: "package parse\n\nfunc b() {}\nfunc c() {}\n", Hash: "h"}, nil
		case "pr.review":
			return json.RawMessage("null"), nil
		}
		return nil, nil
	})
	a.prefs.Side = sideReview
	tt := ui.NewTester(a.view, 1280, 1200)
	frameUntil(t, tt, "list", func() bool { return tt.HasText("Fix the parser") })
	if err := tt.Click("Fix the parser"); err != nil {
		t.Fatal(err)
	}
	g := a.side.pulls.page
	if g == nil {
		t.Fatal("no page")
	}
	frameUntil(t, tt, "page", func() bool { return g.res != nil })
	tt.Frame()
	shot(t, tt, "pr-page")
	// Copilot's badges of severity show as their description, not HTML.
	if texts := strings.Join(tt.Texts(), "\n"); strings.Contains(texts, "<picture") || !strings.Contains(texts, "[High severity] Guard the index") || !strings.Contains(texts, "[High severity] Return no fallback · New") {
		t.Errorf("Copilot's badges: %q", tt.Texts())
	}
	for _, want := range []string{"ann wants to merge fix into main", "bug", "Reviewers", "Awaiting review", "Changes requested", "Approved", "Needs a test.", "eve", "Bot notes", "Old note", "outdated · parse.go:9", "parse.go:2", "Off by one?", "Fixed."} {
		if !tt.HasText(want) {
			t.Errorf("no %q; texts %q", want, tt.Texts())
		}
	}
	if tt.HasText("bot") {
		t.Error("an HTML comment shows")
	}
	if tt.HasText("hidden & shown") {
		t.Error("a <details> shows folded")
	}
	if err := tt.Click("Bot notes"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("hidden & shown") {
		t.Errorf("an opened <details> hides its text; texts %q", tt.Texts())
	}
	if rs := prReviewersOf(&view); len(rs) != 3 || rs[0] != (prReviewer{login: "cid", state: "CHANGES_REQUESTED"}) || rs[2] != (prReviewer{login: "bob", pending: true}) {
		t.Errorf("reviewers %+v", rs)
	}

	if err := tt.Click("Files (1)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("parse.go"); err != nil {
		t.Fatalf("%v; texts %q", err, tt.Texts())
	}
	frameUntil(t, tt, "diff", func() bool { sf := g.files["parse.go"]; return sf != nil && sf.d != nil })
	tt.Frame()
	tt.Frame()
	shot(t, tt, "pr-page-files")
	for _, want := range []string{"Off by one?", "Fixed."} {
		if !tt.HasText(want) {
			t.Errorf("no %q; texts %q", want, tt.Texts())
		}
	}
	if tt.HasText("Old note") {
		t.Error("an outdated comment shows on the diff")
	}
	if err := tt.RightClick("parse.go"); err != nil {
		t.Fatal(err)
	}
	if m := tt.Menu(); m != nil {
		t.Errorf("a file of a pull request not checked out has a menu %q", m)
	}
	tt.CloseMenu()

	g.res.Checkout = "/tmp/demo-fix"
	tt.Frame()
	if err := tt.RightClick("parse.go"); err != nil {
		t.Fatal(err)
	}
	if m := tt.Menu(); !slices.Contains(m, "Open in Pane") {
		t.Errorf("menu %q", m)
	}
	tt.CloseMenu()
}

// A pull request's draft review shows on its diffs, the agent's comments
// marked; deleting one deletes it in kerod's draft; Post Review, once the
// user confirms it, posts it with the verdict chosen.
func TestPRDraftReview(t *testing.T) {
	a := testApp(t)
	gitDemo(a)
	noBrowser(t)
	view := proto.PRView{PullRequest: demoPulls().PRs[0], Repo: demoPulls().Repos[0], State: "OPEN", HeadOID: "h1", MergeBase: "mb", Viewer: "me",
		Files: []proto.GitFile{{Path: "parse.go", Status: "modified", Added: 2, Removed: 1, From: "mb", To: "h1"}}}
	draft := proto.PRReviewDraft{Repo: "me/demo", Remote: "origin", Number: 7, Head: "h1", MergeBase: "mb", Agent: "zz", Summary: "One bug.",
		Comments: []proto.PRDraftComment{{ID: 1, Path: "parse.go", Side: "RIGHT", Line: 3, Body: "This drops a token.", By: "agent"}}}
	ops := make(chan proto.PRReviewParams, 8)
	var mu sync.Mutex
	posted := false
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "pr.view":
			return view, nil
		case "git.file":
			return proto.GitText{Old: "package parse\n\nfunc a() {}\n", New: "package parse\n\nfunc b() {}\nfunc c() {}\n", Hash: "h"}, nil
		case "pr.review":
			var p proto.PRReviewParams
			json.Unmarshal(raw, &p)
			if p.Op != "get" {
				ops <- p
			}
			mu.Lock()
			defer mu.Unlock()
			switch p.Op {
			case "delete":
				draft.Comments = nil
			case "post":
				d := draft
				d.Posted = "https://github.com/me/demo/pull/7#review"
				posted = true
				return d, nil
			}
			if posted {
				return json.RawMessage("null"), nil
			}
			return draft, nil
		}
		return nil, nil
	})
	a.prefs.Side = sideReview
	tt := ui.NewTester(a.view, 1280, 720)
	frameUntil(t, tt, "list", func() bool { return tt.HasText("Fix the parser") })
	if err := tt.Click("Fix the parser"); err != nil {
		t.Fatal(err)
	}
	g := a.side.pulls.page
	frameUntil(t, tt, "draft", func() bool { return g.res != nil && g.review.draft != nil })
	if !tt.HasText("Your review, 1 comment") || g.review.summary != "One bug." {
		t.Errorf("summary %q; texts %q", g.review.summary, tt.Texts())
	}
	g.tab = prFiles
	tt.Frame()
	if err := tt.Click("parse.go"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, "diff", func() bool { sf := g.files["parse.go"]; return sf != nil && sf.d != nil })
	tt.Frame()
	tt.Frame()
	shot(t, tt, "pr-draft")
	for _, want := range []string{"This drops a token.", "Agent", "parse.go:3"} {
		if !tt.HasText(want) {
			t.Errorf("no %q; texts %q", want, tt.Texts())
		}
	}
	// The viewer isn't the author: every verdict is there.
	if !tt.HasText("Request Changes") {
		t.Error("no Request Changes")
	}

	if err := tt.Click("Delete Comment"); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-ops:
		if p.Op != "delete" || p.ID != 1 || p.Number != 7 {
			t.Errorf("deleted %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the comment wasn't deleted in kerod")
	}
	frameUntil(t, tt, "deleted", func() bool { return len(g.review.draft.Comments) == 0 })

	g.review.event = "REQUEST_CHANGES"
	a.confirmPost(g)
	if a.confirm == nil || !strings.Contains(a.confirm.title, "me/demo#7") {
		t.Fatalf("confirm %+v", a.confirm)
	}
	a.confirm.run()
	select {
	case p := <-ops:
		if p.Op != "post" || p.Event != "REQUEST_CHANGES" {
			t.Errorf("posted %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("not posted")
	}
	frameUntil(t, tt, "posted", func() bool { return !g.review.posting && g.review.draft == nil })
	// The bar stays, for another review, with nothing of the one posted.
	if !tt.HasText("Your review, no comments yet") || g.review.summary != "" {
		t.Errorf("summary %q; texts %q", g.review.summary, tt.Texts())
	}
}

// Next Comment goes through the comments on a pull request's diffs, the
// draft review's and the threads posted, in the order of the files, then
// of the lines: each on the Files tab, its file unfolded, in view.
func TestPRCommentJump(t *testing.T) {
	a := testApp(t)
	gitDemo(a)
	noBrowser(t)
	var long []string
	for i := range 120 {
		long = append(long, "line "+strconv.Itoa(i))
	}
	oldLong := strings.Join(long, "\n") + "\n"
	// Every line changed: nothing folds, the comments far apart.
	for i := range long {
		long[i] += " changed"
	}
	newLong := strings.Join(long, "\n") + "\n"
	view := proto.PRView{PullRequest: demoPulls().PRs[0], Repo: demoPulls().Repos[0], State: "OPEN", HeadOID: "h1", MergeBase: "mb", Viewer: "me",
		Files: []proto.GitFile{
			{Path: "a.go", Status: "modified", Added: 2, Removed: 1, From: "mb", To: "h1"},
			{Path: "b.go", Status: "modified", Added: 120, Removed: 120, From: "mb", To: "h1"},
		},
		LineComments: []proto.PRLineComment{{ID: 5, Path: "a.go", Body: "Posted thread.", Author: "cid", Side: "RIGHT", Line: 3}},
	}
	// The draft's comments come first in the draft, but are on the second
	// file, the one far down first: near its top, then far down.
	draft := proto.PRReviewDraft{Repo: "me/demo", Remote: "origin", Number: 7, Head: "h1", MergeBase: "mb", Agent: "zz",
		Comments: []proto.PRDraftComment{
			{ID: 1, Path: "b.go", Side: "RIGHT", Line: 101, Body: "Agent's note far down.", By: "agent"},
			{ID: 2, Path: "b.go", Side: "RIGHT", Line: 11, Body: "Agent's note near the top.", By: "agent"},
		}}
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "pr.view":
			return view, nil
		case "git.file":
			var p proto.GitParams
			json.Unmarshal(raw, &p)
			if p.Path == "b.go" {
				return proto.GitText{Old: oldLong, New: newLong, Hash: "hb"}, nil
			}
			return proto.GitText{Old: "package a\n\nfunc a() {}\n", New: "package a\n\nfunc b() {}\nfunc c() {}\n", Hash: "ha"}, nil
		case "pr.review":
			return draft, nil
		}
		return nil, nil
	})
	a.prefs.Side = sideReview
	tt := ui.NewTester(a.view, 1280, 720)
	frameUntil(t, tt, "list", func() bool { return tt.HasText("Fix the parser") })
	if err := tt.Click("Fix the parser"); err != nil {
		t.Fatal(err)
	}
	g := a.side.pulls.page
	frameUntil(t, tt, "draft", func() bool { return g.res != nil && g.review.draft != nil })
	tt.Frame()
	if _, ok := tt.Find("3"); !ok || g.tab != prConversation {
		t.Errorf("tab %q; texts %q", g.tab, tt.Texts())
	}
	inView := func(text string) bool {
		r, ok := tt.Find(text)
		return ok && r.Y >= 0 && r.Y+r.H <= 720
	}

	if err := tt.Click("Next Comment"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, "the thread on a.go", func() bool { return inView("Posted thread.") })
	if _, ok := tt.Find("1/3"); g.tab != prFiles || !ok || g.at.thread != 5 {
		t.Errorf("tab %q, at %+v; texts %q", g.tab, g.at, tt.Texts())
	}
	if !a.fileCollapsed(prFileKey(g.res, "b.go"), proto.GitFile{}) {
		t.Error("b.go unfolded before its comment was jumped to")
	}

	if err := tt.Click("Next Comment"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, "the draft's first comment on b.go, in view", func() bool { return inView("Agent's note near the top.") })
	for range 3 {
		tt.Frame()
	}
	if g.at.draft != 2 || inView("Agent's note far down.") {
		t.Errorf("at %+v, the next comment in view already", g.at)
	}
	// The next in the same file, its diff shown already.
	if err := tt.Click("Next Comment"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, "the draft's comment on b.go, in view", func() bool { return inView("Agent's note far down.") })
	for range 3 {
		tt.Frame()
	}
	if !inView("Agent's note far down.") || g.at.draft != 1 || g.rv.at != 1 {
		t.Errorf("at %+v, rv.at %d", g.at, g.rv.at)
	}
	// It is there: the user scrolls freely again.
	if g.reveal != 0 {
		t.Errorf("still revealing, %d frames left", g.reveal)
	}
	shot(t, tt, "pr-jump")
	// And back up, in the same file.
	if err := tt.Click("Previous Comment"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, "the comment above, in view", func() bool { return inView("Agent's note near the top.") })
	if err := tt.Click("Next Comment"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, "the comment below again", func() bool { return inView("Agent's note far down.") })

	// Round, both ways.
	if err := tt.Click("Next Comment"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if g.at.thread != 5 {
		t.Errorf("after the last, at %+v", g.at)
	}
	if err := tt.Click("Previous Comment"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if g.at.draft != 1 {
		t.Errorf("before the first, at %+v", g.at)
	}
}

// Polling learns a repository's pull requests first, and notifies of
// none; then of each new one, but, of all, the user's own; once for each,
// and none after a restart, which the prefs remember them through.
func TestPullsPoll(t *testing.T) {
	a := testApp(t)
	a.st.Projects[0].Dir = "/tmp/demo"
	a.set.PRNotify = "all"
	var notes []string
	old := showNote
	showNote = func(o mygo.NotificationOptions, click func()) { notes = append(notes, o.Title+": "+o.Body) }
	t.Cleanup(func() { showNote = old })
	var mu sync.Mutex
	prs := []proto.PullRequest{{Number: 7, Title: "Fix", Author: "ann"}}
	asked := make(chan proto.PRListParams, 8)
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		if method != "pr.list" {
			return nil, nil
		}
		var p proto.PRListParams
		json.Unmarshal(raw, &p)
		asked <- p
		mu.Lock()
		defer mu.Unlock()
		l := demoPulls()
		l.PRs, l.Viewer = slices.Clone(prs), "me"
		return l, nil
	})
	run := func() []proto.PullRequest {
		t.Helper()
		var res proto.PRList
		if err := a.local().cl.Call("pr.list", proto.PRListParams{Dir: "/tmp/demo", Viewer: true}, &res); err != nil {
			t.Fatal(err)
		}
		<-asked
		return a.pullsPolled([]polled{{a.local(), "p1", "", res}}, true)
	}
	if f := run(); len(f) != 0 {
		t.Errorf("the first poll notified of %+v", f)
	}
	mu.Lock()
	prs = append(prs, proto.PullRequest{Number: 9, Title: "Mine", Author: "me"}, proto.PullRequest{Number: 8, Title: "New", Author: "bob"})
	mu.Unlock()
	if f := run(); len(f) != 1 || f[0].Number != 8 {
		t.Errorf("notified of %+v", f)
	}
	if len(notes) != 1 || notes[0] != "New pull request in me/demo: #8 New · bob" {
		t.Errorf("notifications %q", notes)
	}
	if f := run(); len(f) != 0 {
		t.Errorf("notified again of %+v", f)
	}
	if got := newApp().prefs.PRSeen[a.local().name+"|me/demo"]; !slices.Equal(got, []int{7, 9, 8}) {
		t.Errorf("remembered %v", got)
	}

	// Polling asks each project's folder, as the settings say, and only
	// once it is time.
	a.poll.last = time.Time{}
	a.pollPulls()
	select {
	case p := <-asked:
		if p.Dir != "/tmp/demo" || p.Filter != "" || !p.Viewer {
			t.Errorf("asked %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("not polled")
	}
	a.poll.busy = false
	a.pollPulls()
	select {
	case p := <-asked:
		t.Errorf("polled again at once: %+v", p)
	case <-time.After(200 * time.Millisecond):
	}
	a.set.PRNotify, a.poll.last = "off", time.Time{}
	a.pollPulls()
	select {
	case p := <-asked:
		t.Errorf("polled while off: %+v", p)
	case <-time.After(200 * time.Millisecond):
	}
}

// The base picker lists every branch of the remote, its default first,
// then the most recent; typing filters them, and Return takes the branch
// the arrows are on as the base.
func TestPRBasePicker(t *testing.T) {
	a := testApp(t)
	g, _ := gitDemo(a)
	g.Branch = "feature"
	noBrowser(t)
	drafts := make(chan proto.PRDraftParams, 4)
	branches := []proto.GitBranch{{Name: "feature", Current: true}, {Name: "origin/HEAD", Remote: true}}
	for i := range 150 {
		branches = append(branches, proto.GitBranch{Name: "origin/feat-" + strconv.Itoa(i), Remote: true, Time: int64(1000 + i)})
	}
	branches = append(branches, proto.GitBranch{Name: "origin/main", Remote: true, Time: 1})
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "pr.draft":
			var p proto.PRDraftParams
			json.Unmarshal(raw, &p)
			drafts <- p
			base := p.Base
			if base == "" {
				base = "main"
			}
			repos := demoPulls().Repos
			repos[0].Default = "main"
			return proto.PRDraft{Repos: repos, Remote: "origin", Base: base, Head: "feature", PushRemote: "origin", MergeBase: "mb",
				Commits: []proto.GitCommit{{Hash: "abc1234567", Subject: "Add the parser"}}}, nil
		case "git.branches":
			return proto.GitBranches{Branches: branches}, nil
		}
		return nil, nil
	})
	a.prefs.Side = sideReview
	tt := ui.NewTester(a.view, 1280, 720)
	frameUntil(t, tt, "list", func() bool { return tt.HasText("Fix the parser") })
	if err := tt.Click("New Pull Request"); err != nil {
		t.Fatal(err)
	}
	f := a.side.pulls.form
	frameUntil(t, tt, "draft", func() bool { return f.draft != nil })
	<-drafts
	if len(f.branches) != 151 || f.branches[0].name != "main" || f.branches[1].name != "feat-149" || f.branches[150].name != "feat-0" {
		t.Fatalf("%d branches, first %v, last %v", len(f.branches), f.branches[:2], f.branches[len(f.branches)-1])
	}

	if err := tt.Click("The branch that the pull request goes into"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !f.picker.open {
		t.Fatal("the picker didn't open")
	}
	tt.Type("feat-1")
	tt.Frame()
	shot(t, tt, "pr-base-picker")
	// The matches, the most recent first: feat-149, feat-148, …
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if f.picker.open {
		t.Error("the picker stays open")
	}
	select {
	case p := <-drafts:
		if p.Base != "feat-148" || p.Remote != "origin" {
			t.Errorf("asked %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no draft of the base chosen")
	}
}

// draftServer answers pr.review as kerod would, roughly: the draft that
// start makes, and comments and a summary kept in it; it reports each op
// but get.
func draftServer(ops chan<- proto.PRReviewParams) func(raw json.RawMessage) (any, error) {
	var mu sync.Mutex
	var dr *proto.PRReviewDraft
	return func(raw json.RawMessage) (any, error) {
		var p proto.PRReviewParams
		json.Unmarshal(raw, &p)
		mu.Lock()
		defer mu.Unlock()
		if p.Op != "get" {
			ops <- p
		}
		switch p.Op {
		case "start":
			if dr == nil {
				dr = &proto.PRReviewDraft{Repo: "me/demo", Remote: "origin", Number: 7, Head: "h1", MergeBase: "mb", Comments: []proto.PRDraftComment{}}
			}
		case "summary":
			dr.Summary = p.Summary
		case "comment":
			c := p.Comment
			c.ID = len(dr.Comments) + 1
			dr.Comments = append(dr.Comments, c)
		case "post":
			d := *dr
			dr = nil
			d.Posted = "https://github.com/me/demo/pull/7#review"
			return d, nil
		}
		if dr == nil {
			return json.RawMessage("null"), nil
		}
		return *dr, nil
	}
}

// A pull request is approved with no comment on its lines: the summary
// and the verdict alone, the draft they post from started as it posts.
func TestPRReviewWithoutComments(t *testing.T) {
	a := testApp(t)
	gitDemo(a)
	noBrowser(t)
	view := proto.PRView{PullRequest: demoPulls().PRs[0], Repo: demoPulls().Repos[0], State: "OPEN", HeadOID: "h1", MergeBase: "mb", Viewer: "me",
		Files: []proto.GitFile{{Path: "parse.go", Status: "modified", Added: 2, Removed: 1, From: "mb", To: "h1"}}}
	ops := make(chan proto.PRReviewParams, 8)
	review := draftServer(ops)
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "pr.view":
			return view, nil
		case "pr.review":
			return review(raw)
		}
		return nil, nil
	})
	a.prefs.Side = sideReview
	tt := ui.NewTester(a.view, 1280, 720)
	frameUntil(t, tt, "list", func() bool { return tt.HasText("Fix the parser") })
	if err := tt.Click("Fix the parser"); err != nil {
		t.Fatal(err)
	}
	g := a.side.pulls.page
	frameUntil(t, tt, "the review's bar", func() bool { return g.res != nil && tt.HasText("Your review, no comments yet") })
	if g.review.draft != nil {
		t.Fatal("a draft before any was written")
	}
	shot(t, tt, "pr-review-bar")
	if err := tt.Click("Approve"); err != nil {
		t.Fatal(err)
	}
	// Typed, then posted while the field has it.
	g.review.summary = "LGTM, thanks."
	tt.Frame()
	if err := tt.Click("Post Review"); err != nil {
		t.Fatal(err)
	}
	if a.confirm == nil {
		t.Fatalf("no confirmation; texts %q", tt.Texts())
	}
	a.confirm.run()
	var got []string
	for len(got) < 3 {
		select {
		case p := <-ops:
			got = append(got, p.Op+":"+p.Summary+p.Event)
		case <-time.After(3 * time.Second):
			t.Fatalf("ops %q", got)
		}
		tt.Frame()
	}
	if want := []string{"start:", "summary:LGTM, thanks.", "post:APPROVE"}; !slices.Equal(got, want) {
		t.Errorf("ops %q, want %q", got, want)
	}
	frameUntil(t, tt, "posted", func() bool { return !g.review.posting })
}

// Start Draft starts a draft with no agent, which then says how an agent
// of the user's adds to it.
func TestPRStartDraft(t *testing.T) {
	a := testApp(t)
	gitDemo(a)
	view := proto.PRView{PullRequest: demoPulls().PRs[0], Repo: demoPulls().Repos[0], State: "OPEN", HeadOID: "h1", MergeBase: "mb", Viewer: "me"}
	ops := make(chan proto.PRReviewParams, 8)
	review := draftServer(ops)
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "pr.view":
			return view, nil
		case "pr.review":
			return review(raw)
		}
		return nil, nil
	})
	a.prefs.Side = sideReview
	tt := ui.NewTester(a.view, 1280, 720)
	frameUntil(t, tt, "list", func() bool { return tt.HasText("Fix the parser") })
	if err := tt.Click("Fix the parser"); err != nil {
		t.Fatal(err)
	}
	g := a.side.pulls.page
	frameUntil(t, tt, "the review's bar", func() bool { return g.res != nil && tt.HasText("Start Draft") })
	if err := tt.Click("Start Draft"); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-ops:
		if p.Op != "start" || p.Number != 7 || p.Agent != "" {
			t.Errorf("started %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no draft started")
	}
	frameUntil(t, tt, "the draft", func() bool { return g.review.draft != nil })
	tt.Frame()
	shot(t, tt, "pr-start-draft")
	if !tt.HasText("Agents add comments with kero pr comment --pr 7.") || tt.HasText("Start Draft") {
		t.Errorf("texts %q", tt.Texts())
	}
}

// A comment on a file, from its header, shows above its diff, and goes to
// the draft as the file's; one posted on a file shows there too, not as
// outdated; the jump goes to them before the file's lines.
func TestPRFileComments(t *testing.T) {
	a := testApp(t)
	gitDemo(a)
	noBrowser(t)
	view := proto.PRView{PullRequest: demoPulls().PRs[0], Repo: demoPulls().Repos[0], State: "OPEN", HeadOID: "h1", MergeBase: "mb", Viewer: "me",
		Files: []proto.GitFile{{Path: "parse.go", Status: "modified", Added: 2, Removed: 1, From: "mb", To: "h1"}},
		LineComments: []proto.PRLineComment{
			{ID: 4, Path: "parse.go", Body: "On a line.", Author: "cid", Side: "RIGHT", Line: 3},
			{ID: 5, Path: "parse.go", Body: "Rename this file?", Author: "dee", File: true},
		}}
	ops := make(chan proto.PRReviewParams, 8)
	review := draftServer(ops)
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "pr.view":
			return view, nil
		case "git.file":
			return proto.GitText{Old: "package parse\n\nfunc a() {}\n", New: "package parse\n\nfunc b() {}\nfunc c() {}\n", Hash: "h"}, nil
		case "pr.review":
			return review(raw)
		}
		return nil, nil
	})
	a.prefs.Side = sideReview
	tt := ui.NewTester(a.view, 1280, 720)
	frameUntil(t, tt, "list", func() bool { return tt.HasText("Fix the parser") })
	if err := tt.Click("Fix the parser"); err != nil {
		t.Fatal(err)
	}
	g := a.side.pulls.page
	frameUntil(t, tt, "page", func() bool { return g.res != nil })
	tt.Frame()
	// The conversation shows it as the file's, not as outdated.
	if !tt.HasText("Rename this file?") || !tt.HasText("parse.go, the whole file") || tt.HasText("outdated") {
		t.Errorf("the file's thread in the conversation; texts %q", tt.Texts())
	}
	g.tab = prFiles
	tt.Frame()
	if err := tt.Click("Comment on File"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, "the diff", func() bool { sf := g.files["parse.go"]; return sf != nil && sf.d != nil })
	tt.Frame()
	tt.Type("Split the parser out.")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyEnter)
	var cm proto.PRDraftComment
	for cm.Path == "" {
		select {
		case p := <-ops:
			if p.Op == "comment" {
				cm = p.Comment
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("not kept; texts %q", tt.Texts())
		}
		tt.Frame()
	}
	if !cm.File || cm.Path != "parse.go" || cm.Line != 0 || cm.Body != "Split the parser out." {
		t.Errorf("kept %+v", cm)
	}
	frameUntil(t, tt, "the comment from kerod", func() bool { return g.review.draft != nil && len(g.review.draft.Comments) == 1 })
	tt.Frame()
	shot(t, tt, "pr-file-comments")
	// Above the diff: the file's comments, then its lines'.
	posted, _ := tt.Find("Rename this file?")
	mine, ok := tt.Find("Split the parser out.")
	line, _ := tt.Find("On a line.")
	if !ok || !tt.HasText("parse.go, the whole file") || posted.Y > line.Y || mine.Y > line.Y {
		t.Errorf("posted %v, mine %v, on a line %v; texts %q", posted, mine, line, tt.Texts())
	}
	if spots := prSpots(g); len(spots) != 3 || spots[2].thread != 4 {
		t.Errorf("spots %+v", spots)
	}
}

// Resolve Conversation resolves the thread on GitHub and folds it at once;
// when GitHub refuses, it shows as it was.
func TestPRResolveThread(t *testing.T) {
	a := testApp(t)
	gitDemo(a)
	noBrowser(t)
	view := proto.PRView{PullRequest: demoPulls().PRs[0], Repo: demoPulls().Repos[0], State: "OPEN", HeadOID: "h1", MergeBase: "mb",
		LineComments: []proto.PRLineComment{
			{ID: 1, Path: "parse.go", Body: "Off by one?", Author: "cid", Side: "RIGHT", Line: 2, Thread: "T1"},
			{ID: 2, ReplyTo: 1, Path: "parse.go", Body: "Fixed.", Author: "ann", Side: "RIGHT", Line: 2},
		}}
	calls := make(chan proto.PRThreadParams, 4)
	var mu sync.Mutex
	refuse := false
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "pr.view":
			return view, nil
		case "pr.review":
			return json.RawMessage("null"), nil
		case "pr.thread":
			var p proto.PRThreadParams
			json.Unmarshal(raw, &p)
			calls <- p
			mu.Lock()
			defer mu.Unlock()
			if refuse {
				return nil, errors.New("not allowed")
			}
			return true, nil
		}
		return nil, nil
	})
	a.prefs.Side = sideReview
	tt := ui.NewTester(a.view, 1280, 900)
	frameUntil(t, tt, "list", func() bool { return tt.HasText("Fix the parser") })
	tt.Click("Fix the parser")
	g := a.side.pulls.page
	frameUntil(t, tt, "thread", func() bool { return g.res != nil && tt.HasText("Resolve Conversation") })
	if err := tt.Click("Resolve Conversation"); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-calls:
		if p.Thread != "T1" || !p.Resolve || p.Number != 7 {
			t.Errorf("resolved %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("not resolved on GitHub")
	}
	tt.Frame()
	if tt.HasText("Fixed.") || !tt.HasText("Resolved") {
		t.Errorf("not folded; texts %q", tt.Texts())
	}
	// Opened, then made unresolved, which GitHub refuses.
	tt.Click("Off by one?")
	tt.Frame()
	mu.Lock()
	refuse = true
	mu.Unlock()
	if err := tt.Click("Unresolve"); err != nil {
		t.Fatalf("%v; texts %q", err, tt.Texts())
	}
	<-calls
	frameUntil(t, tt, "resolved again", func() bool { return g.res.LineComments[0].Resolved })
}

// No draft comment is lost on the Files tab: one on a file too large to
// show whole sits under its line of the patch shown, on either side; one
// on lines the diff has no line for (past the patch's hunks, or collapsed
// away from a change) shows above the file's diff; one on a file the pull
// request no longer changes shows atop the files; and a folded file counts
// its drafts. The gutter's comment on a patch is on the file's lines.
func TestPRCommentsOffDiff(t *testing.T) {
	a := testApp(t)
	gitDemo(a)
	noBrowser(t)
	view := proto.PRView{PullRequest: demoPulls().PRs[0], Repo: demoPulls().Repos[0], State: "OPEN", HeadOID: "h1", MergeBase: "mb", Viewer: "me",
		Files: []proto.GitFile{
			{Path: "Reader.cs", Status: "modified", Added: 1, Removed: 1, From: "mb", To: "h1"},
			{Path: "Translations.json", Status: "modified", Added: 5, Removed: 1, From: "mb", To: "h1"},
		}}
	// Two hunks, the second at the file's line 21416, which a patch's
	// texts have from their fourth line (new) and third (old).
	patch := "diff --git a/Translations.json b/Translations.json\n--- a/Translations.json\n+++ b/Translations.json\n" +
		"@@ -10,2 +10,3 @@\n x\n+y\n z\n" +
		"@@ -21416,6 +21417,9 @@\n a\n b\n c\n-d\n+D1\n+D2\n+D3\n+D4\n e\n f\n"
	var lines []string
	for i := range 12 {
		lines = append(lines, "line "+itoa(i))
	}
	old := strings.Join(lines, "\n") + "\n"
	lines[1] = "changed"
	nw := strings.Join(lines, "\n") + "\n"
	edits := make(chan proto.PRDraftComment, 4)
	draft := proto.PRReviewDraft{Repo: "me/demo", Remote: "origin", Number: 7, Head: "h1", MergeBase: "mb", Comments: []proto.PRDraftComment{
		{ID: 1, Path: "Reader.cs", Side: "RIGHT", Line: 3, Body: "On the reader.", By: "agent"},
		{ID: 2, Path: "Translations.json", Side: "RIGHT", Start: 21420, Line: 21425, Body: "Missing translations.", By: "agent"},
		{ID: 3, Path: "Translations.json", Side: "LEFT", Line: 21419, Body: "Was d.", By: "agent"},
		{ID: 4, Path: "Translations.json", Side: "RIGHT", Line: 30000, Body: "Past the hunks.", By: "agent"},
		{ID: 5, Path: "Reader.cs", Side: "RIGHT", Line: 12, Body: "Far from the change.", By: "agent"},
		{ID: 6, Path: "gone.txt", Side: "RIGHT", Line: 5, Body: "On a file gone.", By: "agent"},
	}}
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "pr.view":
			return view, nil
		case "git.file":
			var p proto.GitParams
			json.Unmarshal(raw, &p)
			if p.Path == "Translations.json" {
				return proto.GitText{Large: true, Patch: patch, Hash: "t"}, nil
			}
			return proto.GitText{Old: old, New: nw, Hash: "r"}, nil
		case "pr.review":
			var p proto.PRReviewParams
			json.Unmarshal(raw, &p)
			if p.Op == "comment" {
				edits <- p.Comment
			}
			return draft, nil
		}
		return nil, nil
	})
	a.prefs.Side = sideReview
	tt := ui.NewTester(a.view, 1280, 2400)
	frameUntil(t, tt, "list", func() bool { return tt.HasText("Fix the parser") })
	if err := tt.Click("Fix the parser"); err != nil {
		t.Fatal(err)
	}
	g := a.side.pulls.page
	frameUntil(t, tt, "the draft", func() bool { return g.res != nil && g.review.draft != nil })
	g.tab = prFiles
	tt.Frame()
	// Folded, the files count their drafts, and the one gone shows.
	if !tt.HasText("On a file gone.") || !tt.HasText("gone.txt:5") || !tt.HasText("3") || !tt.HasText("2") {
		t.Errorf("folded; texts %q", tt.Texts())
	}
	a.side.changes.collapsed = map[string]bool{}
	for _, f := range view.Files {
		a.side.changes.collapsed[prFileKey(&view, f.Path)] = false
	}
	frameUntil(t, tt, "the diffs", func() bool {
		r, tr := g.files["Reader.cs"], g.files["Translations.json"]
		return r != nil && r.d != nil && tr != nil && tr.d != nil
	})
	tt.Frame()
	tt.Frame()
	shot(t, tt, "pr-comments-off-diff")
	for _, cm := range draft.Comments {
		if !tt.HasText(cm.Body) {
			t.Errorf("comment %d not shown; texts %q", cm.ID, tt.Texts())
		}
	}
	at := func(sf *sideFile) map[int]editor.DiffAnnotation {
		m := map[int]editor.DiffAnnotation{}
		for _, an := range sf.d.Annotations {
			if id, ok := an.Key.(int); ok {
				m[id] = an
			}
		}
		return m
	}
	reader, tr := at(g.files["Reader.cs"]), at(g.files["Translations.json"])
	want := map[int]editor.DiffAnnotation{
		2: {Side: editor.DiffNew, Line: 3 + 8},
		3: {Side: editor.DiffOld, Line: 2 + 3},
	}
	for id, w := range want {
		if got, ok := tr[id]; !ok || got.Side != w.Side || got.Line != w.Line {
			t.Errorf("comment %d under %+v, want side %d line %d", id, got, w.Side, w.Line)
		}
	}
	if _, ok := tr[4]; ok {
		t.Errorf("past the hunks, under a line: %+v", tr[4])
	}
	if got, ok := reader[1]; !ok || got.Line != 2 {
		t.Errorf("on the reader under %+v", got)
	}
	if _, ok := reader[5]; ok {
		t.Errorf("on a collapsed line, under it: %+v", reader[5])
	}
	// Above its diff: the comment on a collapsed line is above the one
	// under its line.
	far, _ := tt.Find("Far from the change.")
	near, _ := tt.Find("On the reader.")
	if far.Y >= near.Y {
		t.Errorf("far %v, near %v", far, near)
	}
	// Those off the diff edit where they show, as Edit does.
	for _, id := range []int{4, 6} {
		i := slices.IndexFunc(g.rv.comments, func(cm *reviewComment) bool { return cm.id == id })
		cm := g.rv.comments[i]
		d := *cm
		d.focus = true
		g.rv.draft, g.rv.edits = &d, cm
		tt.Frame()
		tt.Type(" More.")
		tt.Frame()
		tt.Key(ui.Cmd, ui.KeyEnter)
		select {
		case e := <-edits:
			if e.ID != id || !strings.HasSuffix(e.Body, " More.") {
				t.Errorf("comment %d edited as %+v", id, e)
			}
		case <-time.After(3 * time.Second):
			t.Errorf("comment %d: no edit kept; texts %q", id, tt.Texts())
		}
		tt.Frame()
	}
	// The gutter's lines of the patch's text are the file's.
	a.startComment(g.files["Translations.json"], editor.DiffNew, 3, 4)
	if dr := g.rv.draft; dr == nil || dr.start != 21416 || dr.end != 21417 {
		t.Errorf("the gutter's comment %+v", dr)
	}
	// With no files, as they couldn't be fetched, the drafts still show.
	g.rv.draft = nil
	g.res.FetchError, g.res.Files = "gh: rate limited", nil
	tt.Frame()
	for _, cm := range draft.Comments {
		if !tt.HasText(cm.Body) && !tt.HasText(cm.Body+" More.") {
			t.Errorf("no files: comment %d not shown; texts %q", cm.ID, tt.Texts())
		}
	}
	if !tt.HasText("gh: rate limited") {
		t.Errorf("no fetch error; texts %q", tt.Texts())
	}
}
