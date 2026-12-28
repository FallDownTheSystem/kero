package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kero/internal/proto"
)

// launchDemo is a clone of a repository with pull request 5, of its branch
// fix, which the clone hasn't fetched: a launch of its review, whose agent
// writes the file started in its folder. The remote answers a fetch, and
// the checkout writes slow.txt, once go and out are there: allow makes one.
func launchDemo(t *testing.T) (d *Daemon, work string, p proto.PRLaunchParams, allow func(name string)) {
	t.Helper()
	setupShell(t)
	d = testDaemon(t)
	up := gitRepo(t)
	runGit(t, up, "checkout", "-q", "-b", "fix")
	os.WriteFile(filepath.Join(up, "slow.txt"), []byte("slow\n"), 0o644)
	os.WriteFile(filepath.Join(up, ".gitattributes"), []byte("slow.txt filter=slow\n"), 0o644)
	runGit(t, up, "add", "-A")
	runGit(t, up, "commit", "-q", "-m", "fix")
	runGit(t, up, "checkout", "-q", "main")
	tmp, _ := filepath.EvalSymlinks(t.TempDir())
	work = filepath.Join(tmp, "work")
	runGit(t, tmp, "clone", "-q", "--single-branch", "-b", "main", up, work)
	d.projects = []proto.Project{{ID: "pr", Name: "work", Dir: work}}
	gate := func(name, then string) string {
		file := filepath.Join(tmp, name+".sh")
		os.WriteFile(file, []byte("#!/bin/sh\necho x >> '"+filepath.Join(tmp, name+".runs")+"'\ni=0\nwhile [ ! -f '"+filepath.Join(tmp, name)+"' ] && [ $i -lt 400 ]; do sleep 0.05; i=$((i+1)); done\n"+then+"\n"), 0o755)
		return file
	}
	runGit(t, work, "config", "remote.origin.uploadpack", gate("go", `exec git-upload-pack "$@"`))
	runGit(t, work, "config", "filter.slow.smudge", gate("out", "exec cat"))
	p = proto.PRLaunchParams{
		Create: proto.CreateParams{Dir: work, Name: "#5", Command: []string{"pwd > started; sleep 30"}, Review: &proto.PRReviewRef{Slug: "me/work", Number: 5}},
		Fetch:  proto.PRFetchParams{Remote: "origin", Number: 5, Head: "fix"},
	}
	t.Cleanup(func() {
		allow("go")
		allow("out")
		for _, s := range d.state().Sessions {
			d.removeSession(s.ID)
		}
		d.stopLaunches()
	})
	allow = func(name string) { os.WriteFile(filepath.Join(tmp, name), nil, 0o644) }
	return d, work, p, allow
}

// launchUntil waits for a session's launch to be as ok says.
func launchUntil(t *testing.T, d *Daemon, id, what string, ok func(s proto.Session) bool) proto.Session {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if s, open := sessionNow(d, id); open && ok(s) {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	s, open := sessionNow(d, id)
	t.Fatalf("%s never: open %v, launch %+v, %+v", what, open, s.Launch, s)
	return s
}

func launched(s proto.Session) bool { return s.Launch == nil }
func launchFailed(s proto.Session) bool {
	return s.Launch != nil && s.Launch.Phase == proto.SetupFailed
}

// undone waits for nothing of a review's worktree to be left.
func undone(t *testing.T, repo string, wt *proto.Worktree) {
	t.Helper()
	var left string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		left = gitOut(t, repo, "branch", "--list", "review/*") + gitOut(t, repo, "worktree", "list", "--porcelain")
		if _, err := os.Stat(wt.Path); err != nil && !strings.Contains(left, "review") {
			return
		}
	}
	t.Errorf("the launch left %s, or %s", wt.Path, left)
}

// A review's session is there before its pull request is fetched, in a
// terminal that tells what goes on; its agent starts by itself in the
// worktree, all checked out, on a branch that pushes to the pull
// request's. A second review meanwhile takes a branch of its own.
func TestLaunchReview(t *testing.T) {
	d, work, p, allow := launchDemo(t)
	s, err := d.launchReview(p)
	if err != nil {
		t.Fatal(err)
	}
	if s.Launch == nil || s.Launch.Phase != proto.SetupRunning || s.Launch.Stage != proto.SetupFetch || s.Status != proto.Working || s.Project != "pr" {
		t.Errorf("session %+v, launch %+v", s, s.Launch)
	}
	if s.Review == nil || s.Review.Number != 5 || s.Worktree == nil || s.Worktree.Branch != "review/pr-5" {
		t.Fatalf("review %+v in %+v", s.Review, s.Worktree)
	}
	if set := d.state().Setups; len(set) != 1 || set[0].Session != s.ID || set[0].Pane != s.Panes[0].ID || stageOf(set[0], proto.SetupFetch).Status != proto.SetupRunning {
		t.Errorf("setups %+v", set)
	}
	pn := d.findPane(s.ID)
	launchUntil(t, d, s.ID, "fetching in the terminal", func(proto.Session) bool { return strings.Contains(pn.readText(true, 0), "Fetching origin/fix") })
	if pn.restart() == nil {
		t.Error("restarted a launch under way")
	}
	if _, err := d.checkWorktree(s.ID); err == nil {
		t.Error("asks what goes with a worktree that isn't made")
	}
	two, err := d.launchReview(p)
	if err != nil || two.Worktree.Branch != "review/pr-5-2" {
		t.Fatalf("the second review on %+v, %v", two.Worktree, err)
	}

	allow("go")
	launchUntil(t, d, s.ID, "the checkout", func(s proto.Session) bool { return s.Launch != nil && s.Launch.Stage == proto.SetupCheckout })
	if _, err := os.Stat(filepath.Join(s.Worktree.Path, "started")); err == nil {
		t.Error("the agent started before its files were there")
	}
	allow("out")
	for _, s := range []proto.Session{s, two} {
		now := launchUntil(t, d, s.ID, "the agent", launched)
		if now.Status == proto.Exited || now.Message != "" || now.Unread {
			t.Errorf("started as %+v", now.Pane)
		}
		wt := now.Worktree.Path
		launchUntil(t, d, s.ID, "the command", func(proto.Session) bool {
			b, _ := os.ReadFile(filepath.Join(wt, "started"))
			return strings.TrimSpace(string(b)) == wt
		})
		os.Remove(filepath.Join(wt, "started"))
		if got := gitOut(t, wt, "status", "--porcelain"); got != "" {
			t.Errorf("the worktree isn't clean: %s", got)
		}
		if got, want := gitOut(t, wt, "rev-parse", "HEAD"), gitOut(t, work, "rev-parse", "origin/fix"); got != want {
			t.Errorf("at %s, want %s", got, want)
		}
		if got := gitOut(t, wt, "symbolic-ref", "--short", "HEAD"); got != s.Worktree.Branch {
			t.Errorf("on %s, want %s", got, s.Worktree.Branch)
		}
		if got := gitOut(t, wt, "config", "branch."+s.Worktree.Branch+".merge"); got != "refs/heads/fix" {
			t.Errorf("pushes to %s", got)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(filepath.Dir(work), "go.runs")); strings.Count(string(b), "x") != 1 {
		t.Errorf("two reviews of one pull request at once fetched it %d times", strings.Count(string(b), "x"))
	}
	if got := setupDone(t, d, s.Worktree.Path); got.Phase != proto.SetupDone || stageOf(got, proto.SetupAgent).Status != proto.SetupDone {
		t.Errorf("setup %+v", got)
	}
}

// A launch that fails says why in the terminal that is open, and in its
// session, which stays with nothing else left; a restart tries again. It
// is there still, failed, after kerod started anew.
func TestLaunchReviewFails(t *testing.T) {
	d, work, p, allow := launchDemo(t)
	allow("go")
	allow("out")
	p.Fetch.Head = "later"
	s, err := d.launchReview(p)
	if err != nil {
		t.Fatal(err)
	}
	now := launchUntil(t, d, s.ID, "the failure", launchFailed)
	if now.Status != proto.Exited || now.ExitCode != 1 || !now.Unread || now.Launch.Stage != proto.SetupFetch || !strings.Contains(now.Launch.Error, "later") || now.Message != now.Launch.Error {
		t.Errorf("failed as %+v, launch %+v", now.Pane, now.Launch)
	}
	if text := d.findPane(s.ID).readText(true, 0); !strings.Contains(text, "couldn't find remote ref") || !strings.Contains(text, "Restart tries again") {
		t.Errorf("the terminal says %q", text)
	}
	if got := setupDone(t, d, s.Worktree.Path); got.Phase != proto.SetupFailed || stageOf(got, proto.SetupFetch).Status != proto.SetupFailed {
		t.Errorf("setup %+v", got)
	}
	undone(t, work, s.Worktree)

	d.saveState()
	next := testDaemon(t)
	next.dir = d.dir
	next.restore()
	d = next
	defer func() { d.removeSession(s.ID) }()
	launchUntil(t, d, s.ID, "the failure, restored", func(s proto.Session) bool { return launchFailed(s) && s.Status == proto.Exited })
	runGit(t, gitOut(t, work, "remote", "get-url", "origin"), "branch", "later", "fix")
	if err := d.findPane(s.ID).restart(); err != nil {
		t.Fatal(err)
	}
	now = launchUntil(t, d, s.ID, "the agent, restarted", launched)
	if _, err := os.Stat(filepath.Join(now.Worktree.Path, "slow.txt")); err != nil || now.Status == proto.Exited || now.ExitCode != 0 {
		t.Errorf("restarted as %+v: %v", now.Pane, err)
	}
}

// Canceling a launch in the middle of its checkout closes its session, as
// closing the session cancels it, and leaves no worktree and no branch;
// nor does one that kerod ended in the middle of, once it starts anew.
func TestLaunchReviewCanceled(t *testing.T) {
	for _, how := range []string{"card", "close", "kerod"} {
		t.Run(how, func(t *testing.T) {
			d, work, p, allow := launchDemo(t)
			allow("go")
			s, err := d.launchReview(p)
			if err != nil {
				t.Fatal(err)
			}
			runs := filepath.Join(filepath.Dir(work), "out.runs")
			launchUntil(t, d, s.ID, "the checkout", func(proto.Session) bool { _, err := os.Stat(runs); return err == nil })
			if _, err := os.Stat(s.Worktree.Path); err != nil {
				t.Fatal(err)
			}
			switch how {
			case "card":
				err = d.cancelSetup(d.state().Setups[0].ID)
			case "close":
				err = d.closeSession(proto.CloseParams{ID: s.ID, RemoveWorktree: true})
			case "kerod":
				d.quit = make(chan struct{})
				d.saveState()
				d.stop()
				d.stopLaunches()
				if _, err := os.Stat(s.Worktree.Path); err != nil {
					t.Error("kerod held its end up to remove the worktree")
				}
				next := testDaemon(t)
				next.dir = d.dir
				next.restore()
				d = next
				defer d.removeSession(s.ID)
				now := launchUntil(t, d, s.ID, "the failure", launchFailed)
				if !strings.Contains(now.Launch.Error, "stopped") || d.findPane(s.ID).proc != nil {
					t.Errorf("restored as %+v, launch %+v", now.Pane, now.Launch)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			undone(t, work, s.Worktree)
			if how == "kerod" {
				return
			}
			if _, open := sessionNow(d, s.ID); open {
				t.Error("the session stays")
			}
			if got := setupDone(t, d, s.Worktree.Path); got.Phase != proto.SetupCancelled {
				t.Errorf("setup %+v", got)
			}
		})
	}
}

// The fetch the app asks for as the dialog opens is the launch's too: it
// fetches no more after it; a fetch asked for always does.
func TestLaunchReviewFetched(t *testing.T) {
	d, work, p, allow := launchDemo(t)
	allow("go")
	allow("out")
	raw, _ := json.Marshal(proto.PRFetchParams{Dir: work, Remote: "origin", Number: 5, Head: "fix"})
	fetches := func() int {
		b, _ := os.ReadFile(filepath.Join(filepath.Dir(work), "go.runs"))
		return strings.Count(string(b), "x")
	}
	for want := 1; want <= 2; want++ {
		if _, err := d.call(nil, "pr.fetch", raw); err != nil || fetches() != want {
			t.Fatalf("%d fetches, want %d: %v", fetches(), want, err)
		}
	}
	s, err := d.launchReview(p)
	if err != nil {
		t.Fatal(err)
	}
	launchUntil(t, d, s.ID, "the agent", launched)
	if fetches() != 2 {
		t.Errorf("%d fetches, want 2", fetches())
	}
}

// A setup script the agent waits for runs in the launch's terminal first,
// once the worktree is there; the agent starts after it.
func TestLaunchReviewSetupScript(t *testing.T) {
	d, work, p, allow := launchDemo(t)
	allow("go")
	allow("out")
	os.WriteFile(filepath.Join(work, "t3.json"), []byte(`{"scripts": [{"name": "Setup", "command": "sleep 0.3; cat slow.txt > script.txt", "runOnWorktreeCreate": true, "async": false}]}`), 0o644)
	p.Create.Command = []string{"cat script.txt > started; sleep 30"}
	s, err := d.launchReview(p)
	if err != nil {
		t.Fatal(err)
	}
	launchUntil(t, d, s.ID, "the agent, after the script", func(proto.Session) bool {
		b, _ := os.ReadFile(filepath.Join(s.Worktree.Path, "started"))
		return string(b) == "slow\n"
	})
	if got := setupDone(t, d, s.Worktree.Path); got.Phase != proto.SetupDone || got.Script != "Setup" || stageOf(got, proto.SetupScript).Status != proto.SetupDone {
		t.Errorf("setup %+v", got)
	}
}
