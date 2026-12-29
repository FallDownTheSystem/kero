package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"kero/internal/github"
	"kero/internal/proto"
)

// stackDemo is the Review view of a repository with a pull request, #38,
// and the stacks given; calls gets each call but the reads, its method
// first, and answers are what they return, by method.
func stackDemo(t *testing.T, answers map[string]any, stacks ...proto.PRStack) (a *App, tt *ui.Tester, calls chan string) {
	t.Helper()
	a = testApp(t)
	gitDemo(a)
	noBrowser(t)
	now := time.Now()
	list := demoPulls()
	list.Viewer, list.Stacks = "me", stacks
	list.PRs = nil
	pr := func(n int, title, head, base string) proto.PullRequest {
		return proto.PullRequest{Number: n, Title: title, Head: head, Base: base, Author: "me", URL: "https://github.com/me/demo/pull/" + strconv.Itoa(n),
			Checks: "success", Created: now.Add(-3 * time.Hour).Unix(), Updated: now.Add(-time.Hour).Unix(), Reviewers: []proto.PRReviewer{{Login: "bob", State: "APPROVED"}}, Review: "APPROVED"}
	}
	for _, s := range stacks {
		for i, l := range slices.Backward(s.Layers) {
			if l.Number != 0 && l.State == "OPEN" && l.Title != "Filtered out" {
				base := s.Base
				if i > 0 {
					base = s.Layers[i-1].Head
				}
				list.PRs = append(list.PRs, pr(l.Number, l.Title, l.Head, base))
			}
		}
	}
	list.PRs = append(list.PRs, pr(38, "Fix a tooltip that stays open", "fix-tooltip", "main"))
	calls = make(chan string, 32)
	pullsCalls(t, a, func(method string, raw json.RawMessage) (any, error) {
		var p struct {
			Number int
			Op     string
		}
		json.Unmarshal(raw, &p)
		switch method {
		case "pr.list":
			return list, nil
		case "pr.drafts", "pr.worktrees":
			return []any{}, nil
		case "pr.review", "pr.guide":
			if p.Op == "start" {
				calls <- method + " " + string(raw)
			}
			return json.RawMessage("null"), nil
		case "pr.view":
			for _, pr := range list.PRs {
				if pr.Number == p.Number {
					return proto.PRView{PullRequest: pr, Repo: list.Repos[0], State: "OPEN", HeadOID: "h" + strconv.Itoa(p.Number), MergeBase: "mb"}, nil
				}
			}
		case "pr.action":
			if p.Op != proto.PRActState {
				calls <- method + " " + string(raw)
			}
			for i := range stacks {
				for _, l := range stacks[i].Layers {
					if l.Number == p.Number {
						return proto.PRActionResult{State: &proto.PRActions{State: "OPEN", Head: l.Head, HeadOID: l.HeadOID, HeadExists: true, Base: "main", Mergeable: "MERGEABLE",
							MergeState: l.MergeState, Methods: []string{github.MethodSquash, github.MethodMerge}, AutoMergeAllowed: true, CanWrite: true, CanUpdate: true,
							CanUpdateBranch: true, CanDeleteBranch: true, Stack: &stacks[i]}}, nil
					}
				}
			}
			return proto.PRActionResult{}, nil
		}
		calls <- method + " " + string(raw)
		return answers[method], nil
	})
	a.prefs.Side, a.prefs.SidebarHidden = sideReview, true
	tt = ui.NewTester(a.view, 1280, 760)
	frameUntil(t, tt, "the list", func() bool { return tt.HasText("Fix a tooltip that stays open") })
	return a, tt, calls
}

func demoStack() proto.PRStack {
	l := func(n int, title, head string) proto.PRLayer {
		return proto.PRLayer{Number: n, Title: title, Head: head, HeadOID: "h" + strconv.Itoa(n), State: "OPEN", MergeState: "CLEAN", Checks: "success",
			URL: "https://github.com/me/demo/pull/" + strconv.Itoa(n)}
	}
	s := proto.PRStack{Number: 5, Base: "main", Layers: []proto.PRLayer{l(41, "Read stacks from GitHub", "stack-read"), l(42, "Group a stack in the Review tab", "stack-rows"), l(43, "Merge a stack from its page", "stack-merge")}}
	s.Layers[2].Checks, s.Layers[2].MergeState = "pending", "BLOCKED"
	return s
}

// asked waits for a call of a method, and returns its parameters.
func asked(t *testing.T, tt *ui.Tester, calls chan string, method string, p any) {
	t.Helper()
	for {
		m, raw, _ := strings.Cut(recv(t, tt, calls, method), " ")
		if m == method {
			if err := json.Unmarshal([]byte(raw), p); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
}

// shots are the view's at its default width, wider, and dark.
func stackShots(t *testing.T, a *App, tt *ui.Tester, name string) {
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		for _, width := range []float32{0, 200, 440} {
			a.prefs.RightWidth = width
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			shot(t, tt, fmt.Sprintf("stack-%s-%g-dark=%t", name, width, dark))
		}
	}
	a.prefs.RightWidth = 0
	tt.SetDark(false)
	tt.Frame()
	tt.Frame()
}

// A stack shows as one group from the newest down to its base, folds to
// its header, and offers the next thing it needs, which is all that its
// state calls for.
func TestStackGroup(t *testing.T) {
	order := func(tt *ui.Tester, want ...string) {
		t.Helper()
		last := float32(-1)
		for _, s := range want {
			r, ok := tt.Find(s)
			if !ok || r.Y <= last {
				t.Fatalf("%q at %v isn't under the one before it; texts %q", s, r, tt.Texts())
			}
			last = r.Y
		}
	}
	behind, merged, open, unlinked := demoStack(), demoStack(), demoStack(), demoStack()
	behind.Layers[1].Behind = true
	merged.Layers[0].State, merged.Layers[1].State, merged.Layers[2].Stale, merged.Layers[2].Worktree = "MERGED", "MERGED", true, "/tmp/wt"
	open.Layers = append(open.Layers[:2:2], proto.PRLayer{Head: "stack-page", Commits: 2, Unpushed: true, Worktree: "/tmp/demo"})
	unlinked.Number = 0
	for i := range unlinked.Layers {
		unlinked.Layers[i].Loose = true
	}
	branches := proto.PRStack{Base: "main", Layers: []proto.PRLayer{{Head: "one", Commits: 3, Unpushed: true}, {Head: "two", Commits: 1, Unpushed: true, Worktree: "/tmp/demo"}}}
	filtered := demoStack()
	filtered.Layers[1].Title = "Filtered out"
	for _, tc := range []struct {
		name  string
		stack proto.PRStack
		next  string // the header's button
		says  string // and what it says under it
		order []string
	}{
		{"ready", demoStack(), "Merge 2…", "", []string{"Stack of 3", "Merge a stack from its page", "Group a stack in the Review tab", "Read stacks from GitHub", "main", "Fix a tooltip that stays open"}},
		{"behind", behind, "Update", "#42, #43 can't merge yet: missing the newest commit of #41.", nil},
		{"merged", merged, "Update", "GitHub has newer commits of stack-merge than this repository.", []string{"Merge a stack from its page", "Group a stack in the Review tab", "Read stacks from GitHub"}},
		{"open", open, "Open 1 PR…", "", []string{"Stack of 3", "stack-page", "2 commits · not pushed · checked out", "Group a stack in the Review tab"}},
		{"unlinked", unlinked, "Link as Stack", "", nil},
		{"branches", branches, "Open 2 PRs…", "", []string{"2 branches", "two", "one", "main"}},
		{"filtered", filtered, "Merge 2…", "", []string{"Merge a stack from its page", "Filtered out", "Read stacks from GitHub"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt, _ := stackDemo(t, nil, tc.stack)
			order(tt, tc.order...)
			for _, b := range []string{"Merge 2…", "Merge…", "Update", "Link as Stack", "Open 1 PR…", "Open 2 PRs…", "Ask Agent"} {
				if (countText(tt.Texts(), b) > 0) != (b == tc.next) {
					t.Errorf("button %q, want only %q", b, tc.next)
				}
			}
			if tc.says != "" && !tt.HasText(tc.says) {
				t.Errorf("doesn't say %q; texts %q", tc.says, tt.Texts())
			}
			stackShots(t, a, tt, tc.name)
			if tc.name != "ready" {
				return
			}
			if err := tt.Click("Stack of 3"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Frame()
			if tt.HasText("Read stacks from GitHub") || !tt.HasText("Fix a tooltip that stays open") {
				t.Errorf("folded: texts %q", tt.Texts())
			}
		})
	}
}

// Merging part of a stack names what goes with it, to the user and to
// kerod, and what stays; auto-merge and Update Branch aren't offered.
func TestStackMergeDialog(t *testing.T) {
	a, tt, calls := stackDemo(t, nil, demoStack())
	if err := tt.Click("Merge 2…"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, "the dialog", func() bool { return tt.HasText("Merge 2 pull requests into main?") })
	tt.Advance(time.Second)
	tt.Frame()
	shot(t, tt, "stack-merge-dialog")
	if countText(tt.Texts(), "merges") != 2 || countText(tt.Texts(), "stays open") != 1 || tt.HasText("Enable Auto-Merge") {
		t.Errorf("dialog %q", tt.Texts())
	}
	if err := tt.Click("Squash and Merge 2"); err != nil {
		t.Fatal(err)
	}
	var p proto.PRActionParams
	asked(t, tt, calls, "pr.action", &p)
	if p.Op != proto.PRActMerge || p.Number != 42 || !slices.Equal(p.With, []int{41}) || p.Head != "h42" {
		t.Errorf("merged with %+v", p)
	}

	// The page has the stack, and goes to another of it.
	tt.Frame()
	if err := tt.Click("Group a stack in the Review tab"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, "the page", func() bool { return tt.HasText("2 of 3") && tt.HasText("Squash and Merge 2…") })
	if !tt.HasText("Ready to merge, with #41 below it.") {
		t.Errorf("page %q", tt.Texts())
	}
	tt.Advance(time.Second)
	tt.Frame()
	shot(t, tt, "stack-page")
	if err := tt.Click("Pull Request Actions"); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(tt.Menu(), func(s string) bool { return strings.Contains(s, "Update Branch") || strings.Contains(s, "Auto-Merge") }) {
		t.Errorf("menu %q", tt.Menu())
	}
	_ = a
}

// An update that conflicts says where, and gives it to an agent with the
// commands that go on from it; without gh's extension, it offers it.
func TestStackUpdateButton(t *testing.T) {
	st := demoStack()
	st.Layers[1].Behind = true
	answers := map[string]any{"pr.stack.update": proto.PRStackUpdated{NoTool: true}}
	a, tt, calls := stackDemo(t, answers, st)
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatalf("%v; texts %q", err, tt.Texts())
		}
	}
	var p proto.PRStackUpdateParams
	click("Update")
	asked(t, tt, calls, "pr.stack.update", &p)
	if p.Number != 41 || p.Op != "" || p.Trunk || p.Keep {
		t.Errorf("updated with %+v", p)
	}
	frameUntil(t, tt, "the offer", func() bool { return tt.HasText("Install GitHub's stack tool?") })
	click("Cancel")
	answers["pr.stack.update"] = proto.PRStackUpdated{Conflict: &proto.PRStackConflict{Number: 43, Head: "stack-merge", Onto: "stack-rows", Files: []string{"pullrow.go"}}}
	frameUntil(t, tt, "Update again", func() bool { return tt.HasText("Update") && !tt.HasText("Install GitHub's stack tool?") })
	click("Update")
	frameUntil(t, tt, "the conflict", func() bool { return tt.HasText("Ask Agent") })
	stackShots(t, a, tt, "conflict")
	click("Ask Agent")
	for {
		m, raw, _ := strings.Cut(recv(t, tt, calls, "the prompt"), " ")
		if m == "send" || m == "create" {
			for _, want := range []string{"#43", "stack-rows", "pullrow.go", "kero pr stack update 43 --keep", "--continue"} {
				if !strings.Contains(raw, want) {
					t.Errorf("%s has no %q: %s", m, want, raw)
				}
			}
			break
		}
	}
}

// Branches of a stack open as pull requests in one go: one left out leaves
// those above it out, and those opened before a failure leave the form.
func TestStackForm(t *testing.T) {
	st := proto.PRStack{Base: "main", Layers: []proto.PRLayer{{Head: "one", Commits: 3}, {Head: "two", Commits: 1, Worktree: "/tmp/demo"}, {Head: "three", Commits: 1}}}
	answers := map[string]any{
		"pr.stack.draft": []proto.PRStackDraft{{Branch: "one", Base: "main", Commits: 3, Files: 5, Title: "First"}, {Branch: "two", Base: "one", Commits: 1, Files: 2, Title: "Second", Body: "Why."},
			{Branch: "three", Base: "two", Commits: 1, Files: 1, Title: "Third"}},
		"pr.stack.open": proto.PRStackOpened{Numbers: []int{50}, URLs: []string{"u"}, Error: "two: a rule says no"},
	}
	a, tt, calls := stackDemo(t, answers, st)
	if err := tt.Click("Open 3 PRs…"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, "the form", func() bool { return tt.HasText("Create 3 Pull Requests") })
	tt.Advance(time.Second)
	tt.Frame()
	shot(t, tt, "stack-form")
	f := a.side.pulls.open
	if err := tt.Click("two"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if f.ticked() != 1 {
		t.Errorf("without two: %d ticked", f.ticked())
	}
	if err := tt.Click("three"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if err := tt.Click("Create 3 Pull Requests"); err != nil {
		t.Fatalf("%v; texts %q", err, tt.Texts())
	}
	var p proto.PRStackOpenParams
	asked(t, tt, calls, "pr.stack.open", &p)
	if p.Base != "main" || len(p.PRs) != 3 || p.PRs[1].Branch != "two" || p.PRs[1].Body != "Why." || p.Draft {
		t.Errorf("opened %+v", p)
	}
	frameUntil(t, tt, "the rest", func() bool { return tt.HasText("Create 2 Pull Requests") })
	if !tt.HasText("Opened #50. The next one failed: two: a rule says no") {
		t.Errorf("texts %q", tt.Texts())
	}
	answers["pr.stack.open"] = proto.PRStackOpened{Numbers: []int{51, 52}, URLs: []string{"u", "v"}}
	if err := tt.Click("Create 2 Pull Requests"); err != nil {
		t.Fatal(err)
	}
	asked(t, tt, calls, "pr.stack.open", &p)
	if p.Base != "one" || !slices.Equal(p.Below, []int{50}) || len(p.PRs) != 2 || p.PRs[0].Branch != "two" {
		t.Errorf("opened the rest with %+v", p)
	}
	frameUntil(t, tt, "the form closed", func() bool { return a.side.pulls.open == nil })
}

// Review Stack starts one agent, whose draft is started on each of the
// stack's pull requests; New Pull Request on Top starts a session on a
// branch stacked on the top one.
func TestStackMenu(t *testing.T) {
	answers := map[string]any{"pr.launch": proto.Session{ID: "rs", Panes: []proto.Pane{{ID: "rp"}}}, "pr.fetch": proto.PRFetched{Branch: "x", Base: "origin/stack-merge"}, "create": proto.Session{ID: "ns"}}
	_, tt, calls := stackDemo(t, answers, demoStack())
	choose := func(item string) {
		t.Helper()
		if err := tt.RightClick("Stack of 3"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(item); err != nil {
			t.Fatalf("%v; menu %q", err, tt.Menu())
		}
	}
	choose("Review Stack…")
	frameUntil(t, tt, "the prompt", func() bool { return tt.HasText("Review a stack of 3") })
	tt.Advance(time.Second)
	tt.Frame()
	shot(t, tt, "stack-review")
	if err := tt.Click("Start Review"); err != nil {
		t.Fatalf("%v; texts %q", err, tt.Texts())
	}
	var l proto.PRLaunchParams
	asked(t, tt, calls, "pr.launch", &l)
	if cmd := strings.Join(l.Create.Command, " "); l.Fetch.Number != 43 || !strings.Contains(cmd, "- #41 \"Read stacks from GitHub\"") || !strings.Contains(cmd, "of stack-rows into stack-read") {
		t.Errorf("launched %+v", l)
	}
	var on []int
	for range 3 {
		var p proto.PRReviewParams
		asked(t, tt, calls, "pr.review", &p)
		if p.Agent != "rp" {
			t.Errorf("draft of %q", p.Agent)
		}
		on = append(on, p.Number)
	}
	if slices.Sort(on); !slices.Equal(on, []int{41, 42, 43}) {
		t.Errorf("drafts on %v", on)
	}

	choose("New Pull Request on Top…")
	frameUntil(t, tt, "the name", func() bool { return tt.HasText("New pull request on top of #43") })
	tt.Type("next")
	tt.Key(0, ui.KeyEnter)
	var p proto.CreateParams
	asked(t, tt, calls, "create", &p)
	if p.Worktree != "next" || p.Base != "origin/stack-merge" || p.StackOn != "stack-merge" {
		t.Errorf("created %+v", p)
	}
}
