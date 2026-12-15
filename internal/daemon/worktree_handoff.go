package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"kero/internal/git"
	"kero/internal/proto"
	"kero/internal/settings"
)

// A session's handoff to another checkout of its repository, as its agent
// or the user asks with kero worktree handoff (after t3code's
// t3_worktree_handoff): a worktree kerod makes for it as kero new
// --worktree does (addWorktree), one that is there already, or the main
// checkout. Once the agent's turn ends, kerod starts the agent's pane
// again in that checkout with the agent's own resume, so that the
// conversation goes on there, and types the prompt it was given to go on
// with. A session moves as often as it is asked to.

// handoffWait is how long a handoff waits for the agent's turn to end:
// one still working after it, as its screen tells, moves all the same,
// which a misread screen would otherwise hold back for good.
const handoffWait = 15 * time.Minute

// handoffQuiet is how long the agent stays idle, and its screen still,
// for its turn to have ended: a turn's tool call can look idle a moment.
const handoffQuiet = 1500 * time.Millisecond

// handoffs are the checkouts that sessions are on their way to, by the
// session's id: one handoff a session, as the worktree made for it is the
// session's, not a pane's.
var handoffs sync.Map

// movingTo tells whether a session but skip, "" for none, is on its way
// to the checkout at path: one that waits for its agent's turn to end is
// in neither checkout's panes yet.
func movingTo(path, skip string) bool {
	found := false
	handoffs.Range(func(sid, to any) bool {
		found = sid != skip && samePath(to.(string), path)
		return !found
	})
	return found
}

// handoffTarget is the checkout a handoff moves to: made for it, or there
// already, the main checkout among them.
type handoffTarget struct {
	wt     *proto.Worktree
	made   bool
	toMain bool
}

// handoff has the agent of p.Pane move to the checkout p names once its
// turn ends (moveWhenIdle), making the worktree when p names a branch
// that has none.
func (d *Daemon) handoff(p proto.HandoffParams) (proto.HandoffResult, error) {
	pn := d.findPane(p.Pane)
	if pn == nil {
		return proto.HandoffResult{}, fmt.Errorf("no session or pane %q", p.Pane)
	}
	d.mu.Lock()
	s := d.sessionOfLocked(pn)
	if s == nil {
		d.mu.Unlock()
		return proto.HandoffResult{}, errors.New("the session closed")
	}
	sid, review := s.id, s.review
	pn.mu.Lock()
	dir, terminal := pn.info.WorkDir(), pn.info.Terminal()
	pn.mu.Unlock()
	d.mu.Unlock()
	if review != nil {
		// Its worktree is the pull request's, which the next review of it
		// takes up again.
		return proto.HandoffResult{}, fmt.Errorf("session %s reviews pull request #%d in its worktree, and stays there", sid, review.Number)
	}
	as, ok := d.agentSessionOf(pn)
	if !terminal || !ok {
		return proto.HandoffResult{}, fmt.Errorf("pane %s %s", pn.info.ID, noConversation)
	}
	if _, busy := handoffs.LoadOrStore(sid, ""); busy {
		return proto.HandoffResult{}, fmt.Errorf("session %s is moving already", sid)
	}
	moving := false
	defer func() {
		if !moving {
			handoffs.Delete(sid)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	r, err := git.Open(ctx, dir)
	if err != nil {
		return proto.HandoffResult{}, fmt.Errorf("pane %s works in no git repository", pn.info.ID)
	}
	tgt, err := d.handoffTarget(ctx, r, dir, p)
	if err != nil {
		return proto.HandoffResult{}, err
	}
	wt := tgt.wt
	// The folder of the repository the agent works in, to start it in the
	// same of the checkout it moves to.
	to := wt.Path
	if rel, err := filepath.Rel(r.Root, dir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		if st, err := os.Stat(filepath.Join(wt.Path, rel)); err == nil && st.IsDir() {
			to = filepath.Join(wt.Path, rel)
		}
	}
	res := proto.HandoffResult{Worktree: *wt, Session: sid, Pane: pn.info.ID, Dir: to, Made: tgt.made, ToMain: tgt.toMain, From: r.Root}
	if st, err := r.Status(ctx); err == nil {
		res.Stay = st.Files
	}

	d.mu.Lock()
	gone := !slices.Contains(d.sessions, s) || !slices.Contains(s.panes, pn)
	going := false
	for path := range d.removing {
		going = going || samePath(path, wt.Path)
	}
	// left is the worktree made for the session that a new one takes the
	// place of, at once: its setup looks for the session it is made for.
	// Any other move changes whose it is once the agent is there (arrive).
	var left *proto.Worktree
	if !gone && !going {
		own := s.worktree
		res.Left = own != nil && !samePath(own.Path, wt.Path)
		if tgt.made {
			s.worktree, left = wt, own
		}
		for _, o := range d.sessions {
			if o != s && d.worksInLocked(o, wt.Path) {
				res.Others = append(res.Others, o.id)
			}
		}
		// From here on the checkout it moves to is in use (movingTo).
		handoffs.Store(sid, wt.Path)
	}
	d.mu.Unlock()
	if gone || going {
		if tgt.made {
			// Nothing is in it yet: it goes as it came.
			if err := d.removeWorktree(ctx, wt.Main, wt.Path, wt.Branch, wt.Base, nil); err != nil {
				d.log.Printf("removing worktree %s: %v", wt.Path, err)
			}
		}
		if going {
			return proto.HandoffResult{}, fmt.Errorf("the worktree %s is being removed", proto.ShortDir(wt.Path))
		}
		return proto.HandoffResult{}, errors.New("the session closed")
	}
	d.changed()
	moving = true
	go d.moveWhenIdle(pn, sid, as, tgt, to, strings.TrimSpace(p.Prompt), left)
	d.log.Printf("session %s hands off to %s", sid, wt.Path)
	return res, nil
}

// handoffTarget finds the checkout p names, of the repository r that the
// pane works in, in dir: its main checkout, the worktree that checks out
// the branch p.Branch or is the folder it names, else a worktree it makes
// for that branch.
func (d *Daemon) handoffTarget(ctx context.Context, r git.Repo, dir string, p proto.HandoffParams) (handoffTarget, error) {
	main := r.Main()
	if main == "" {
		return handoffTarget{}, errors.New("the repository has no main checkout to move in")
	}
	ref := strings.TrimSpace(p.Branch)
	if !p.Main && ref == "" {
		return handoffTarget{}, errors.New("name a branch or a worktree to move to, or the main checkout")
	}
	cos, err := r.Checkouts(ctx)
	if err != nil {
		return handoffTarget{}, err
	}
	// A folder is named in full: a branch's name is no path of kerod's.
	folder := filepath.IsAbs(ref)
	var at *git.Checkout
	for i := range cos {
		co := &cos[i]
		if co.Prunable {
			continue
		}
		if p.Main && sameDir(co.Path, main) || !p.Main && (co.Branch == ref || folder && sameDir(co.Path, ref)) {
			at = co
			break
		}
	}
	if at == nil {
		if p.Main {
			return handoffTarget{}, fmt.Errorf("the main checkout %s is gone", proto.ShortDir(main))
		}
		if folder {
			return handoffTarget{}, fmt.Errorf("%s is no worktree of this repository", proto.ShortDir(ref))
		}
		base := p.Base
		if base == "" && settings.Load().WorktreeBase == "current" {
			base = "HEAD"
		}
		wt, err := d.addWorktree(dir, proto.CreateParams{Worktree: ref, Base: base})
		if err != nil {
			return handoffTarget{}, err
		}
		return handoffTarget{wt: wt, made: true}, nil
	}
	if sameDir(at.Path, r.Root) {
		return handoffTarget{}, fmt.Errorf("the pane works in %s already", proto.ShortDir(at.Path))
	}
	return handoffTarget{wt: &proto.Worktree{Path: at.Path, Branch: at.Branch, Main: main}, toMain: sameDir(at.Path, main)}, nil
}

// worksInLocked tells whether session s works in the checkout at path: a
// pane of it does, or kero made it for s. d.mu is held.
func (d *Daemon) worksInLocked(s *session, path string) bool {
	if s.worktree != nil && samePath(s.worktree.Path, path) {
		return true
	}
	for _, p := range s.panes {
		p.mu.Lock()
		in := proto.Within(p.info.WorkDir(), path)
		p.mu.Unlock()
		if in {
			return true
		}
	}
	return false
}

// moveWhenIdle starts the agent of pn, of session sid, again in dir, of
// the checkout tgt, once its turn ended, resuming its conversation as;
// then types prompt, once it waits for one. left is the session's own
// worktree that the one made for this move took the place of.
func (d *Daemon) moveWhenIdle(pn *pane, sid string, as proto.AgentSession, tgt handoffTarget, dir, prompt string, left *proto.Worktree) {
	defer handoffs.Delete(sid)
	if !d.awaitQuiet(pn, handoffWait, false) {
		return
	}
	wt := tgt.wt
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		// Removed while the agent worked on: it stays where it is, with
		// its conversation.
		d.log.Printf("pane %s stays: %s, which it was to move to, is gone", pn.info.ID, dir)
		return
	}
	note := fmt.Sprintf("Moved to the worktree %s, on %s", proto.ShortDir(wt.Path), wt.Branch)
	if tgt.toMain {
		note = fmt.Sprintf("Moved to the main checkout %s, on %s", proto.ShortDir(wt.Path), wt.Branch)
	}
	err := pn.relaunch(dir, resumeCommand(&as), note, func() {
		// Claude Code keeps a conversation in the folder of the
		// directory it ran in, and resumes it from the one it runs in.
		if as.Agent == "claude" {
			if err := moveClaudeTranscript(as.ID, dir); err != nil {
				d.log.Printf("moving claude conversation %s to %s: %v", as.ID, dir, err)
			}
		}
	})
	if err != nil {
		d.log.Printf("pane %s moving to %s: %v", pn.info.ID, dir, err)
		return
	}
	d.arrive(pn, tgt, left)
	d.changed()
	d.log.Printf("pane %s resumes %s conversation %s in %s", pn.info.ID, as.Agent, as.ID, dir)
	if prompt == "" {
		return
	}
	// The agent starts, and draws its conversation, before it takes one.
	if !d.awaitQuiet(pn, 2*time.Minute, true) {
		return
	}
	pn.paste(prompt)
	go pn.submit(time.Now())
}

// arrive settles whose the worktrees are, once the agent of pn started
// again in the checkout tgt: a worktree the session left before is its
// own again, any other that was there already is not; and the worktree
// made for the session that it moved off, left when tgt was made for it,
// is one it left (proto.Session.Left), for the app to ask what becomes of
// it, unless a session works in it still, which keeps it, unasked.
func (d *Daemon) arrive(pn *pane, tgt handoffTarget, left *proto.Worktree) {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.sessionOfLocked(pn)
	if s == nil {
		return
	}
	if !tgt.made {
		own := s.worktree
		at := slices.IndexFunc(s.left, func(w proto.Worktree) bool { return samePath(w.Path, tgt.wt.Path) })
		switch {
		case own != nil && samePath(own.Path, tgt.wt.Path):
		case at >= 0:
			back := s.left[at]
			s.worktree, s.left = &back, slices.Delete(s.left, at, at+1)
		default:
			s.worktree = nil
		}
		if own != nil && s.worktree != own {
			left = own
		}
	}
	if left == nil || movingTo(left.Path, "") {
		return
	}
	for _, o := range d.sessions {
		if d.worksInLocked(o, left.Path) {
			return
		}
	}
	if !slices.ContainsFunc(s.left, func(w proto.Worktree) bool { return samePath(w.Path, left.Path) }) {
		s.left = append(s.left, *left)
	}
}

// leftLocked is the worktree session s left at path, the first for "",
// and its place among them; -1 for none. d.mu is held.
func leftLocked(s *session, path string) (proto.Worktree, int) {
	for i, w := range s.left {
		if path == "" || samePath(w.Path, path) {
			return w, i
		}
	}
	return proto.Worktree{}, -1
}

// forgetLeft takes the worktree at path from those session ref left.
func (d *Daemon) forgetLeft(ref, path string) {
	d.mu.Lock()
	if s := d.findSessionLocked(ref); s != nil {
		if _, i := leftLocked(s, path); i >= 0 {
			s.left = slices.Delete(s.left, i, i+1)
		}
	}
	d.mu.Unlock()
	d.changed()
}

// checkLeft tells what removing the worktree at path that a session left
// would lose, the first it left for "". One that is gone, or that another
// checkout took the place of, is none it left any more.
func (d *Daemon) checkLeft(ref, path string) (proto.WorktreeCheck, error) {
	d.mu.Lock()
	s := d.findSessionLocked(ref)
	if s == nil {
		d.mu.Unlock()
		return proto.WorktreeCheck{}, fmt.Errorf("no session %q", ref)
	}
	wt, i := leftLocked(s, path)
	sid := s.id
	shared := i >= 0 && d.worktreeSharedLocked(nil, wt.Path)
	d.mu.Unlock()
	if i < 0 {
		return proto.WorktreeCheck{}, fmt.Errorf("session %s left no such worktree of its own", sid)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := os.Stat(wt.Path); os.IsNotExist(err) {
		// Removed meanwhile, as kero worktree remove does: nothing to ask.
		d.forgetLeft(sid, wt.Path)
		return proto.WorktreeCheck{}, fmt.Errorf("the worktree %s is gone already", proto.ShortDir(wt.Path))
	}
	if r, err := git.Open(ctx, wt.Path); err == nil {
		if st, err := r.Status(ctx); err == nil && st.Branch != wt.Branch {
			d.forgetLeft(sid, wt.Path)
			return proto.WorktreeCheck{}, fmt.Errorf("%s checks out %s now, not %s, which was made for the session", proto.ShortDir(wt.Path), cmp.Or(st.Branch, "no branch"), wt.Branch)
		}
	}
	return worktreeLosses(wt, shared)
}

// endLeft answers for the worktree a session left, at p.Path: it is the
// session's no more, and with p.Remove it goes, unless a session works in
// it or is on its way to it. Without p.Force it refuses, keeping the
// question, when removing it would lose changes; and a removal that fails
// keeps the question too.
func (d *Daemon) endLeft(p proto.LeftParams) error {
	wc, err := d.checkLeft(p.ID, p.Path)
	if err != nil {
		return err
	}
	if !p.Remove {
		d.forgetLeft(p.ID, wc.Path)
		return nil
	}
	if !wc.Shared && !p.Force && wc.Files > 0 {
		return fmt.Errorf("the worktree has %s: --force removes it anyway", wc.Losses())
	}
	// As it is now, not as the check found it: a session may have moved
	// into it since. Marked as going under the same lock, a handoff that
	// comes after this finds it so.
	d.mu.Lock()
	shared := d.worktreeSharedLocked(nil, wc.Path)
	var done func()
	if !shared {
		done = d.markRemovingLocked(wc.Path)
	}
	d.mu.Unlock()
	if shared {
		d.forgetLeft(p.ID, wc.Path)
		return nil
	}
	defer done()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := d.removeWorktree(ctx, wc.Main, wc.Path, wc.Branch, wc.Base, nil); err != nil {
		return fmt.Errorf("the worktree stays: %w", err)
	}
	d.forgetLeft(p.ID, wc.Path)
	d.log.Printf("worktree %s removed", wc.Path)
	return nil
}

// awaitQuiet waits until pn is idle, or in error, with a still screen
// (handoffQuiet), and with agent an agent's that Kero knows runs in it;
// or until timeout, which is quiet enough for a handoff. false: the pane
// closed, or kerod ends.
func (d *Daemon) awaitQuiet(pn *pane, timeout time.Duration, agent bool) bool {
	end := time.After(timeout)
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
		case <-end:
			return !agent
		case <-d.quit:
			return false
		}
		pn.mu.Lock()
		info, closed := pn.info, pn.closed
		pn.mu.Unlock()
		if closed {
			return false
		}
		now := time.Now()
		still := now.Sub(time.UnixMilli(info.Activity)) >= handoffQuiet && now.Sub(time.UnixMilli(info.Since)) >= handoffQuiet
		if (info.Status == proto.Idle || info.Status == proto.Failed) && still && (!agent || info.Agent != "") {
			return true
		}
	}
}

// relaunch ends the pane's shell, with what runs in it, and starts one
// in dir that runs command, under a note in the pane's history; between
// the two, once the program ended, then runs.
func (s *pane) relaunch(dir string, command []string, note string, then func()) error {
	s.mu.Lock()
	if s.closed || s.term == nil {
		s.mu.Unlock()
		return errors.New("the pane closed")
	}
	proc := s.proc
	// Its end is the pane's no more (exited), and the agent's session
	// goes on in the next (tick).
	s.proc = nil
	s.dropLive()
	s.progress = ""
	s.info.Process, s.info.Agent, s.info.Runtime, s.info.ProcessDir = "", "", "", ""
	s.info.Dir, s.info.Command = dir, command
	s.seen, s.looked = "", false
	s.term.Feed([]byte("\r\n\x1b[0;2m[" + note + "]\x1b[0m\r\n"))
	s.frame()
	s.mu.Unlock()
	if proc != nil {
		proc.Close()
		select {
		case <-proc.exited:
		case <-time.After(3 * time.Second):
			proc.Kill()
			select {
			case <-proc.exited:
			case <-time.After(2 * time.Second):
			}
		}
	}
	if then != nil {
		then()
	}
	return s.start(command, nil)
}

// moveClaudeTranscript moves Claude Code's transcript of conversation id,
// with the folder of its subagents' and tools' beside it, to the folder
// it keeps dir's conversations in.
func moveClaudeTranscript(id, dir string) error {
	path, _, err := claudeTranscript(id)
	if err != nil {
		return err
	}
	name := claudeProject(dir)
	if len(name) > 200 {
		// Claude shortens it with a hash of its own.
		return fmt.Errorf("%s is too long a path to move a conversation to", dir)
	}
	to := filepath.Join(filepath.Dir(filepath.Dir(path)), name)
	if filepath.Clean(to) == filepath.Dir(path) {
		return nil
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	if err := os.Rename(path, filepath.Join(to, id+".jsonl")); err != nil {
		return err
	}
	side := strings.TrimSuffix(path, ".jsonl")
	if st, err := os.Stat(side); err == nil && st.IsDir() {
		return os.Rename(side, filepath.Join(to, id))
	}
	return nil
}

// claudeProject is the name of Claude Code's folder of the conversations
// of dir, under its projects: dir with a dash for each character but an
// ASCII letter or digit.
func claudeProject(dir string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, dir)
}
