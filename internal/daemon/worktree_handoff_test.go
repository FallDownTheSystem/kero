package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"kero/internal/proto"
)

// A handoff makes the session's own worktree at once, and once the
// agent's pane is quiet starts it again in the same folder of the
// worktree, with Claude Code's transcript moved to that folder's. The
// session moves on from there: to the main checkout, which leaves its
// worktree for the user to keep or remove, and back into a worktree that
// is there already. A pane with no agent's conversation can't hand off.
func TestWorktreeHandoff(t *testing.T) {
	d := testDaemon(t)
	repo := gitRepo(t)
	os.MkdirAll(filepath.Join(repo, "web"), 0o755)
	os.WriteFile(filepath.Join(repo, "web", "x.txt"), []byte("x\n"), 0o644)
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-q", "-m", "web")
	d.projects = []proto.Project{{ID: "pr", Name: "repo", Dir: repo}}
	from := filepath.Join(repo, "web")

	claude := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	project := func(dir string) string {
		return filepath.Join(claude, "projects", regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(dir, "-"))
	}
	os.MkdirAll(filepath.Join(project(from), "conv1", "subagents"), 0o755)
	os.WriteFile(filepath.Join(project(from), "conv1.jsonl"), []byte("{}\n"), 0o644)

	shell, err := d.create(proto.CreateParams{Dir: from})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.handoff(proto.HandoffParams{Pane: shell.Panes[0].ID, Branch: "nope"}); err == nil || !strings.Contains(err.Error(), "no agent") {
		t.Errorf("a shell's pane handed off: %v", err)
	}

	s, err := d.create(proto.CreateParams{Dir: from})
	if err != nil {
		t.Fatal(err)
	}
	pn := d.findPane(s.Panes[0].ID)
	pn.mu.Lock()
	pn.info.AgentSession = &proto.AgentSession{Agent: "claude", ID: "conv1"}
	pn.mu.Unlock()
	own := func() (wt, left *proto.Worktree) {
		d.mu.Lock()
		defer d.mu.Unlock()
		ss := d.findSessionLocked(s.ID)
		if len(ss.left) > 0 {
			left = &ss.left[0]
		}
		return ss.worktree, left
	}
	// moved waits for the pane to start again in dir, resuming conv1.
	moved := func(dir string) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for {
			pn.mu.Lock()
			at, cmd, as := pn.info.Dir, pn.info.Command, pn.info.AgentSession
			pn.mu.Unlock()
			if at == dir {
				if len(cmd) != 3 || cmd[0] != "claude" || cmd[2] != "conv1" || as == nil || as.ID != "conv1" {
					t.Errorf("restarted with %q, agent %+v", cmd, as)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the pane is still in %s, not %s", at, dir)
			}
			time.Sleep(100 * time.Millisecond)
		}
		// The pane has its folder before its shell ended and the
		// transcript moved: the handoff is done once its guard is gone.
		for {
			if _, busy := handoffs.Load(s.ID); !busy {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the handoff didn't end")
			}
			time.Sleep(50 * time.Millisecond)
		}
		if _, err := os.Stat(filepath.Join(project(dir), "conv1.jsonl")); err != nil {
			t.Errorf("the transcript didn't move to %s: %v", dir, err)
		}
		if _, err := os.Stat(filepath.Join(project(dir), "conv1", "subagents")); err != nil {
			t.Errorf("its subagents didn't move to %s: %v", dir, err)
		}
	}

	res, err := d.handoff(proto.HandoffParams{Pane: pn.info.ID, Branch: "feat/move"})
	if err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(repo, ".kero", "worktrees", "feat-move")
	to := filepath.Join(wt, "web")
	if res.Path != wt || res.Branch != "feat/move" || res.Base != "main" || res.Dir != to || res.Session != s.ID || !res.Made || res.Left {
		t.Fatalf("result %+v", res)
	}
	if got, _ := own(); got == nil || got.Path != wt {
		t.Fatalf("the session's worktree is %+v", got)
	}
	if _, err := d.handoff(proto.HandoffParams{Pane: pn.info.ID, Branch: "again"}); err == nil || !strings.Contains(err.Error(), "moving already") {
		t.Errorf("handed off a session that moves: %v", err)
	}
	// On its way there, the worktree is in use: none removes it.
	d.mu.Lock()
	onWay := d.worktreeSharedLocked(nil, wt)
	d.mu.Unlock()
	if !onWay {
		t.Error("the worktree a session moves to is free to remove")
	}
	moved(to)
	if _, err := os.Stat(filepath.Join(project(from), "conv1.jsonl")); !os.IsNotExist(err) {
		t.Errorf("the transcript stays where it was: %v", err)
	}
	if _, err := d.handoff(proto.HandoffParams{Pane: pn.info.ID, Branch: "feat/move"}); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("handed off to the checkout it works in: %v", err)
	}

	// Off its own worktree, to the main checkout: the worktree is left.
	os.WriteFile(filepath.Join(wt, "new.txt"), []byte("new\n"), 0o644)
	res, err = d.handoff(proto.HandoffParams{Pane: pn.info.ID, Main: true})
	if err != nil {
		t.Fatal(err)
	}
	if !sameDir(res.Path, repo) || res.Branch != "main" || res.Dir != from || res.Made || !res.ToMain || !res.Left || res.Stay != 1 {
		t.Fatalf("result to main %+v", res)
	}
	// Its own until the agent is off it: a kerod that ends meanwhile
	// restores the session where it still works.
	if got, left := own(); got == nil || got.Path != wt || left != nil {
		t.Fatalf("before it left: worktree %+v, left %+v", got, left)
	}
	moved(from)
	if got, left := own(); got != nil || left == nil || left.Path != wt {
		t.Fatalf("after leaving: worktree %+v, left %+v", got, left)
	}

	// Back into it, by its folder: its own again, and nothing to ask.
	res, err = d.handoff(proto.HandoffParams{Pane: pn.info.ID, Branch: wt})
	if err != nil {
		t.Fatal(err)
	}
	if res.Path != wt || res.Branch != "feat/move" || res.Made || res.Left {
		t.Fatalf("result back %+v", res)
	}
	// What the user was asked of it stands until then: an answer for
	// another worktree than the one asked of changes nothing.
	if err := d.endLeft(proto.LeftParams{ID: s.ID, Path: filepath.Join(repo, "other"), Remove: true, Force: true}); err == nil {
		t.Error("answered for a worktree the session didn't leave")
	}
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("the worktree went: %v", err)
	}
	moved(to)
	if got, left := own(); got == nil || got.Path != wt || left != nil {
		t.Fatalf("back in it: worktree %+v, left %+v", got, left)
	}

	// Off it again: it goes when the user says so, its changes by force.
	if _, err = d.handoff(proto.HandoffParams{Pane: pn.info.ID, Main: true}); err != nil {
		t.Fatal(err)
	}
	moved(from)
	wc, err := d.checkLeft(s.ID, wt)
	if err != nil || wc.Path != wt || wc.Files != 1 || wc.Shared {
		t.Fatalf("check of the left worktree %+v: %v", wc, err)
	}
	if err := d.endLeft(proto.LeftParams{ID: s.ID, Remove: true}); err == nil {
		t.Error("removed a left worktree with changes, unforced")
	}
	if _, left := own(); left == nil {
		t.Fatal("a refused removal forgot the left worktree")
	}
	if err := d.endLeft(proto.LeftParams{ID: s.ID, Remove: true, Force: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("the left worktree stays: %v", err)
	}
	if got, left := own(); got != nil || left != nil {
		t.Errorf("after its removal: worktree %+v, left %+v", got, left)
	}
	d.removeSession(s.ID)
	d.removeSession(shell.ID)
}

// A session that closes with its worktree to remove keeps the worktree
// when it is another than the one the user was asked of, as after a move
// while the question stood; and a session that reviews a pull request
// stays in the worktree of it.
func TestCloseAfterMove(t *testing.T) {
	d := testDaemon(t)
	repo := gitRepo(t)
	d.projects = []proto.Project{{ID: "pr", Name: "repo", Dir: repo}}
	s, err := d.create(proto.CreateParams{Dir: repo, Worktree: "topic"})
	if err != nil {
		t.Fatal(err)
	}
	wt := s.Worktree.Path
	d.mu.Lock()
	d.findSessionLocked(s.ID).review = &proto.PRReviewRef{Number: 42}
	d.mu.Unlock()
	if _, err := d.handoff(proto.HandoffParams{Pane: s.Panes[0].ID, Main: true}); err == nil || !strings.Contains(err.Error(), "#42") {
		t.Errorf("a review's session handed off: %v", err)
	}
	if err := d.closeSession(proto.CloseParams{ID: s.ID, RemoveWorktree: true, Force: true, Worktree: filepath.Join(repo, "asked")}); err != nil {
		t.Fatal(err)
	}
	if d.findPane(s.Panes[0].ID) != nil {
		t.Error("the session stays open")
	}
	if _, err := os.Stat(wt); err != nil {
		t.Errorf("the worktree the user wasn't asked of went: %v", err)
	}
}

// A Claude Code whose hook told no conversation has the one Claude Code
// records for its process, found under the pane's shell.
func TestClaudeSessionUnder(t *testing.T) {
	claude := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	dir := filepath.Join(claude, "sessions")
	os.MkdirAll(dir, 0o755)
	write := func(name string, pid int, id string) {
		b, _ := json.Marshal(map[string]any{"pid": pid, "sessionId": id})
		os.WriteFile(filepath.Join(dir, name), b, 0o644)
	}
	write("1.json", os.Getpid(), "mine")
	write("2.json", 1<<30, "gone")
	os.WriteFile(filepath.Join(dir, "3.json"), []byte("{"), 0o644)
	if got := claudeSessionUnder(os.Getppid(), 0); got != "mine" {
		t.Errorf("under the parent: %q", got)
	}
	if got := claudeSessionUnder(os.Getpid(), 0); got != "" {
		t.Errorf("under the process itself: %q", got)
	}

	d := testDaemon(t)
	s, err := d.create(proto.CreateParams{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	pn := d.findPane(s.Panes[0].ID)
	if _, ok := d.agentSessionOf(pn); ok {
		t.Error("a shell has an agent's conversation")
	}
	pn.mu.Lock()
	pn.info.Agent, pn.shellPID = "claude", os.Getppid()
	pn.mu.Unlock()
	as, ok := d.agentSessionOf(pn)
	if !ok || as.Agent != "claude" || as.ID != "mine" {
		t.Errorf("found %+v, %v", as, ok)
	}
	// Read anew each time, as the agent may go on to another; and what
	// its hook tells is the last word.
	write("1.json", os.Getpid(), "next")
	if as, _ := d.agentSessionOf(pn); as.ID != "next" {
		t.Errorf("after the agent went on to another: %+v", as)
	}
	pn.mu.Lock()
	pn.info.AgentSession = &proto.AgentSession{Agent: "claude", ID: "told"}
	pn.mu.Unlock()
	if as, _ := d.agentSessionOf(pn); as.ID != "told" {
		t.Errorf("with the hook's: %+v", as)
	}
	d.removeSession(s.ID)
}
