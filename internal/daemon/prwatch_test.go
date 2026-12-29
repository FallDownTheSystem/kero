package daemon

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kero/internal/git"
	"kero/internal/github"
	"kero/internal/proto"
)

// The watch tells the agent of failing checks at once, even on its first
// look, once per head; of passing checks, conflicts and others' comments
// as pr-watch-wake says; and of comments alone ten times at most.
func TestPRWatched(t *testing.T) {
	link := &proto.SessionPR{Slug: "acme/web", Number: 7}
	now := time.Unix(1000, 0)
	pr := func(head string, checks ...string) github.Watched {
		w := github.Watched{Number: 7, State: "OPEN", HeadOID: head, Base: "main", Mergeable: "MERGEABLE", URL: "https://github.com/acme/web/pull/7"}
		for i, st := range checks {
			w.Checks = append(w.Checks, github.Check{Name: "job" + string(rune('a'+i)), State: st})
		}
		return w
	}

	// Still running: nothing yet.
	_, wt, msg := watched(link, prWatch{}, pr("h1", "success", "pending"), nil, "me", "all", now)
	if msg != "" {
		t.Fatalf("pending checks told: %q", msg)
	}
	// One failed: told, with its name; not again for the same head.
	next, wt, msg := watched(link, wt, pr("h1", "success", "failure"), nil, "me", "failures", now)
	if !strings.Contains(msg, "checks failed") || !strings.Contains(msg, "jobb") || strings.Contains(msg, "joba") {
		t.Fatalf("failure told as %q", msg)
	}
	if next.Checks != "failure" || len(next.Failed) != 1 {
		t.Fatalf("link after failure: %+v", next)
	}
	if _, _, msg = watched(link, wt, pr("h1", "success", "failure"), nil, "me", "all", now); msg != "" {
		t.Fatalf("same failure told again: %q", msg)
	}
	// A new head passes: told with all, not with failures.
	if _, _, msg = watched(link, wt, pr("h2", "success"), nil, "me", "failures", now); msg != "" {
		t.Fatalf("pass told with failures: %q", msg)
	}
	_, wt2, msg := watched(link, wt, pr("h2", "success"), nil, "me", "all", now)
	if !strings.Contains(msg, "passed") {
		t.Fatalf("pass not told: %q", msg)
	}
	// A failure on the very first look is told: the PR was just made.
	if _, _, msg = watched(link, prWatch{}, pr("h1", "failure"), nil, "me", "all", now); !strings.Contains(msg, "checks failed") {
		t.Fatalf("first-look failure not told: %q", msg)
	}
	// But a pass on the first look, and the comments already there, aren't.
	old := pr("h2", "success")
	old.Comments = []github.Comment{{Author: "bob", Body: "old", Created: time.Unix(500, 0)}}
	_, first, msg := watched(link, prWatch{}, old, nil, "me", "all", now)
	if msg != "" {
		t.Fatalf("first look told %q", msg)
	}

	// A conflict: told once, until it merges again.
	conflict := pr("h2", "success")
	conflict.Mergeable = "CONFLICTING"
	_, wt3, msg := watched(link, wt2, conflict, nil, "me", "failures", now)
	if !strings.Contains(msg, "merge conflicts") {
		t.Fatalf("conflict not told: %q", msg)
	}
	if _, _, msg = watched(link, wt3, conflict, nil, "me", "failures", now); msg != "" {
		t.Fatalf("conflict told again: %q", msg)
	}

	// Comments: others' are told, the user's own aren't, nor any with
	// failures; then ten wakes at most for comments alone.
	wt = first
	for i := 1; i <= 12; i++ {
		got := pr("h2", "success")
		at := time.Unix(int64(500+i*10), 0)
		got.Comments = []github.Comment{{Author: "me", Body: "mine", Created: at}}
		lines := []github.LineComment{{Author: "bot", Path: "a.go", Line: 3, Body: "nit " + string(rune('A'+i)), Created: at}}
		if i == 1 {
			if _, _, m := watched(link, wt, got, lines, "me", "failures", now); m != "" {
				t.Fatalf("comment told with failures: %q", m)
			}
		}
		_, wt, msg = watched(link, wt, got, lines, "me", "all", now)
		switch {
		case i <= prWatchMaxWakes && (!strings.Contains(msg, "bot on a.go:3") || strings.Contains(msg, "mine")):
			t.Fatalf("comment %d told as %q", i, msg)
		case i > prWatchMaxWakes && msg != "":
			t.Fatalf("comment %d told past the cap: %q", i, msg)
		}
	}
	// Past the cap, a failure still wakes, with the comments along.
	got := pr("h3", "failure")
	got.Comments = []github.Comment{{Author: "bob", Body: "late", Created: time.Unix(900, 0)}}
	if _, _, msg = watched(link, wt, got, nil, "me", "all", now); !strings.Contains(msg, "checks failed") || !strings.Contains(msg, "bob commented: late") {
		t.Fatalf("failure past the cap told as %q", msg)
	}
}

func TestParsePRURL(t *testing.T) {
	r, n, ok := github.ParsePRURL("https://github.com/acme/web/pull/42/files")
	if !ok || n != 42 || r.Slug() != "acme/web" {
		t.Fatalf("got %v %d %v", r, n, ok)
	}
	for _, bad := range []string{"https://github.com/acme/web/issues/42", "https://gitlab.com/acme/web/pull/42", "42"} {
		if _, _, ok := github.ParsePRURL(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
}

// A review's session is linked to the pull request it reviews, as its
// branch pushes there, but its agent hears nothing of the watch, nor the
// user in its place: not of a conflict, checks or comments, nor what an
// older kerod left waiting. The session that works on it hears all of it,
// told first, whichever way the message comes, that Kero sent it and that
// one who only reviews pushes nothing, as an agent asked to review in a
// session that isn't marked so hears it too.
func TestPRWatchLeavesReviewsAlone(t *testing.T) {
	enterWait = 50 * time.Millisecond
	t.Cleanup(func() { enterWait = 2 * time.Second })
	d := testDaemon(t)
	d.prw = newPRWatcher(d)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	owner, typed := agentSession(t, d)
	reviewer, silent := agentSession(t, d)

	// gh answers with #7, of feature, in conflict and failing; with a
	// comment once there is one.
	bin := t.TempDir()
	comments := filepath.Join(bin, "comments")
	os.WriteFile(comments, []byte("[]"), 0o644)
	os.WriteFile(filepath.Join(bin, "gh"), []byte(`#!/bin/sh
case "$*" in
"pr list "*"--head feature "*) echo '[{"number":7,"title":"Feature","url":"https://github.com/acme/web/pull/7","headRefName":"feature","baseRefName":"main","headRepositoryOwner":{"login":"acme"}}]' ;;
"pr list "*) echo '[]' ;;
"pr view 7 "*) echo '{"number":7,"title":"Feature","url":"https://github.com/acme/web/pull/7","state":"OPEN","headRefOid":"h1","headRefName":"feature","baseRefName":"main","mergeable":"CONFLICTING","statusCheckRollup":[{"name":"build","status":"COMPLETED","conclusion":"FAILURE"}],"comments":'"$(cat `+comments+`)"'}' ;;
*" user "*) echo me ;;
*graphql*) echo '{"data":{"repository":{}}}' ;;
*) echo '[]' ;;
esac
`), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	// The branches as a checkout of the pull request and a review of it
	// have them.
	work := gitRepo(t)
	runGit(t, work, "branch", "-M", "main")
	runGit(t, work, "remote", "add", "origin", "https://github.com/acme/web")
	runGit(t, work, "update-ref", "refs/remotes/origin/feature", "main")
	r, err := git.Open(context.Background(), work)
	if err != nil {
		t.Fatal(err)
	}
	on := func(pn *pane, branch string) string {
		runGit(t, work, "branch", branch)
		if err := r.SetPushTarget(context.Background(), branch, "origin", "feature"); err != nil {
			t.Fatal(err)
		}
		pn.mu.Lock()
		pn.info.Git = &proto.GitInfo{Root: work, Branch: branch, Head: "h1", Upstream: "origin/feature", Default: "main"}
		pn.mu.Unlock()
		sid, _ := d.paneSession(pn.info.ID)
		return sid
	}
	on(owner, "feature")
	reviews := on(reviewer, "review/pr-7")
	d.findSessionLocked(reviews).review = &proto.PRReviewRef{Slug: "acme/web", Number: 7}

	now := time.Now()
	look := func() {
		t.Helper()
		// To link it, to look at it, and to tell of it.
		for range 3 {
			now = now.Add(2 * prWatchStep)
			setAgent(owner, proto.Idle)
			setAgent(reviewer, proto.Idle)
			d.prw.look(now)
		}
	}
	quiet := func(when string) {
		t.Helper()
		if b, _ := os.ReadFile(silent); len(b) > 0 || queued(d, reviewer.info.ID) > 0 {
			t.Fatalf("%s, the reviewing agent was told %q", when, b)
		}
		ps := d.findSessionLocked(reviews).pr
		if ps.link() == nil || ps.Link.Number != 7 || ps.Link.Mergeable != "CONFLICTING" || ps.Link.Checks != "failure" {
			t.Fatalf("%s, the review's pull request is %+v", when, ps.link())
		}
		if len(ps.Watch.Pending) > 0 {
			t.Errorf("%s, %q waits for the reviewing agent", when, ps.Watch.Pending)
		}
	}
	// What each message is to say before anything it asks for.
	noted := func(msg, asks string) {
		t.Helper()
		note, rest, ok := strings.Cut(msg, "\n\n")
		if !ok || !strings.HasPrefix(note, "Kero PR watch:") || !strings.Contains(note, "not from the user") || !strings.Contains(note, "reviewing it, change and push nothing") {
			t.Errorf("a message starts %q", note)
		}
		if !strings.Contains(rest, asks) {
			t.Errorf("%q doesn't ask to %q", rest, asks)
		}
	}

	look()
	quiet("after a conflict and a failure")
	got := typedIn(t, typed, "resolve the conflicts, and push")
	noted(strings.ReplaceAll(got, "\r", "\n"), "fix it and push") // a paste's line breaks

	// Comments, which come to the owner's agent through its listener.
	os.WriteFile(comments, []byte(`[{"author":{"login":"bob"},"body":"Rename this.","createdAt":"2100-01-01T00:00:00Z"}]`), 0o644)
	event := listen(t, d, owner)
	look()
	quiet("after a comment")
	noted((<-event).Text, "address those that ask for changes")

	// What an older kerod kept for the review, with its agent there and
	// gone.
	events := app(d)
	for _, agent := range []string{"claude", ""} {
		d.findSessionLocked(reviews).pr.Watch.Pending = []string{"Kero PR watch: resolve the conflicts, and push."}
		setAgent(reviewer, proto.Idle)
		reviewer.info.Agent = agent
		d.prw.look(now)
		quiet("restored with agent " + agent)
	}
	for len(events) > 0 {
		if m := <-events; m.Event == "notice" {
			t.Errorf("the user was told %+v", m.Notice)
		}
	}
}
