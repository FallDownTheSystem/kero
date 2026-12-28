package daemon

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"kero/internal/git"
	"kero/internal/proto"
	"kero/internal/settings"
)

// Starting a review (pr.launch): its session and terminal come first,
// then, behind them, the pull request's fetch and the checkout of its
// worktree, which on a large repository take a while. The terminal, the
// pane's Message and the worktree's progress card tell how far it is, and
// the agent starts in that terminal once the worktree is ready. Canceled,
// by its card or as its pane closes, it removes what it made and closes
// the pane; failed, it removes that too, and the pane stays, exited, with
// why, for a restart to try again.

// launchFetchFresh is how old a fetch of the pull request a launch takes
// as it is: the one the app asked for as the review's dialog opened.
const launchFetchFresh = 2 * time.Minute

// launch is a review's worktree on its way, or failed: its pane's, whose
// info.Launch tells which.
type launch struct {
	p      proto.PRLaunchParams
	wt     proto.Worktree // what it makes
	made   bool           // it began to make wt, which it hasn't removed; the pane's mu
	fresh  time.Duration  // how old a fetch it takes as it is (fetchPR)
	setup  *worktreeSetup
	cancel context.CancelFunc
	done   chan struct{} // closed once it ended
	opened time.Duration // how long the session took to show
	steps  []string      // how long each step took, for the log
}

// savedLaunch is a launch in the state on disk. One that was under way as
// kerod ended comes back failed.
type savedLaunch struct {
	Params   proto.PRLaunchParams `json:"params"`
	Worktree proto.Worktree       `json:"worktree"`
	Made     bool                 `json:"made,omitempty"`
	Stage    string               `json:"stage"`
	Error    string               `json:"error,omitempty"`
}

// saved is l for the state on disk; the pane's mu is held.
func (l *launch) saved(at *proto.Launch) *savedLaunch {
	return &savedLaunch{Params: l.p, Worktree: l.wt, Made: l.made, Stage: at.Stage, Error: at.Error}
}

// launchReview starts a review's session, and readies its worktree in the
// background. It asks git where the repository is, and nothing slower.
func (d *Daemon) launchReview(p proto.PRLaunchParams) (proto.Session, error) {
	began := time.Now()
	c := &p.Create
	if p.Fetch.Number <= 0 || p.Fetch.Remote == "" {
		return proto.Session{}, errors.New("no pull request to review")
	}
	dir, err := d.cleanDir(c.Dir)
	if err != nil {
		return proto.Session{}, err
	}
	r, err := launchRepo(dir)
	if err != nil {
		return proto.Session{}, err
	}
	// Of the main checkout from here on: a restart may come after the
	// worktree it was asked from is gone.
	c.Dir, p.Fetch.Dir, p.Fetch.Pane = r.Main(), r.Main(), ""
	d.mu.Lock()
	project := d.projectFor(c.Project, dir)
	d.mu.Unlock()
	now := time.Now().UnixMilli()
	s := &session{id: newID(), project: project, name: strings.TrimSpace(c.Name), created: now, review: c.Review}
	pn, err := newPane(d, s.id, proto.Pane{ID: newID(), Command: c.Command, Status: proto.Idle, Since: now, Created: now, Cols: c.Cols, Rows: c.Rows})
	if err != nil {
		return proto.Session{}, err
	}
	s.panes, s.focus = []*pane{pn}, pn.info.ID
	d.launchMu.Lock()
	l := d.newLaunch(r, s, pn, p)
	l.fresh = launchFetchFresh
	info := d.addSession(s, c.After)
	d.launchMu.Unlock()
	l.opened = time.Since(began)
	d.log.Printf("session %s created for a review in %s", s.id, l.wt.Path)
	go d.runLaunch(r, s, pn, l)
	return info, nil
}

// launchRepo returns the repository of dir, which kero can make worktrees
// of.
func launchRepo(dir string) (git.Repo, error) {
	if dir == "" {
		return git.Repo{}, errors.New("a worktree needs a directory in a git repository")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := git.Open(ctx, dir)
	if err != nil {
		return r, fmt.Errorf("%s is in no git repository", proto.ShortDir(dir))
	}
	if r.Main() == "" {
		return r, errors.New("kero makes worktrees of a repository with a main checkout, not a bare one's")
	}
	return r, nil
}

// newLaunch gives s and its pane a launch of p, on a branch and in a
// folder nothing has yet, which s claims with it; d.launchMu is held.
func (d *Daemon) newLaunch(r git.Repo, s *session, pn *pane, p proto.PRLaunchParams) *launch {
	got := d.prFetched(r, p.Fetch, s)
	p.Create.Worktree, p.Create.Base, p.Create.PushRemote, p.Create.PushBranch = got.Branch, got.Base, got.PushRemote, got.PushBranch
	wt := proto.Worktree{Path: worktreePath(r.Main(), got.Branch, settings.Load().WorktreeDir), Branch: got.Branch, Base: got.Base, Main: r.Main()}
	t := newWorktreeSetup(wt.Main, wt.Path, wt.Branch)
	t.info.Session, t.info.Pane = s.id, pn.info.ID
	t.stage(proto.SetupFetch, proto.SetupRunning, wt.Base)
	l := &launch{p: p, wt: wt, setup: t, cancel: t.cancel, done: make(chan struct{})}
	d.mu.Lock()
	s.worktree = &wt
	d.mu.Unlock()
	pn.mu.Lock()
	pn.launch = l
	pn.info.Launch = &proto.Launch{Phase: proto.SetupRunning, Stage: proto.SetupFetch}
	pn.info.Dir = wt.Path
	pn.info.Message, pn.info.ExitCode, pn.info.Unread = "", 0, false
	pn.setStatus(proto.Working)
	pn.mu.Unlock()
	d.addSetup(t)
	return l
}

// relaunchReview runs the launch of pane pn, which failed, again: on a
// branch of its own again, as another may have taken the first's name, and
// fetched anew, whatever was wrong with the last fetch.
func (d *Daemon) relaunchReview(pn *pane) error {
	d.launchMu.Lock()
	defer d.launchMu.Unlock()
	began := time.Now()
	pn.mu.Lock()
	l, at := pn.launch, pn.info.Launch
	closed := pn.closed
	pn.mu.Unlock()
	switch {
	case closed:
		return errors.New("the pane closed")
	case l == nil || at.Phase == proto.SetupRunning:
		return fmt.Errorf("the worktree of pane %s is on its way already", pn.info.ID)
	}
	r, err := launchRepo(l.wt.Main)
	if err != nil {
		return err
	}
	d.mu.Lock()
	s := d.sessionOfLocked(pn)
	d.mu.Unlock()
	if s == nil {
		return errors.New("the session closed")
	}
	next := d.newLaunch(r, s, pn, l.p)
	next.opened = time.Since(began)
	go d.runLaunch(r, s, pn, next)
	return nil
}

// runLaunch readies the worktree of l and starts the agent in it, or
// undoes what it did.
func (d *Daemon) runLaunch(r git.Repo, s *session, pn *pane, l *launch) {
	defer close(l.done)
	t := l.setup
	ctx, cancel := context.WithTimeout(t.ctx, gitLongTimeout)
	defer cancel()
	stage, err := d.readyWorktree(ctx, r, pn, l)
	if err == nil {
		started := time.Now()
		if stage, err = proto.SetupAgent, d.startLaunched(pn, l); err == nil {
			go d.runSetup(t)
			go d.logLaunch(pn, l, started)
			return
		}
	}
	if d.quitting() {
		return // the next kerod's to undo, as the state on disk tells it
	}
	defer d.markRemoving(l.wt.Path)()
	if t.ctx.Err() != nil {
		d.removePane(pn.info.ID, "as its review was canceled") // unless that is what canceled it
		d.mu.Lock()
		if s.worktree != nil && s.worktree.Path == l.wt.Path {
			s.worktree = nil // the session goes on in its other panes
		}
		d.mu.Unlock()
		d.undoLaunch(pn, l)
		d.endSetup(t, "")
		return
	}
	if ctx.Err() != nil {
		err = fmt.Errorf("it took longer than %d minutes", int(gitLongTimeout.Minutes()))
	}
	d.log.Printf("review of #%d: %s failed: %v", l.p.Fetch.Number, stage, err)
	// Its first line for the app, all of it in the terminal.
	why, _, _ := strings.Cut(plain(err.Error()), "\n")
	said := why
	if ge := (*git.Error)(nil); errors.As(err, &ge) && ge.Output != "" {
		said = plain(ge.Output)
	}
	pn.launchFailed(stage, why, said)
	d.setStage(t, stage, proto.SetupFailed, why)
	d.undoLaunch(pn, l)
	d.endSetup(t, "")
}

// readyWorktree fetches the pull request of l and makes its worktree, up
// to its submodules, and returns the stage it got to.
func (d *Daemon) readyWorktree(ctx context.Context, r git.Repo, pn *pane, l *launch) (stage string, err error) {
	t, f, wt := l.setup, l.p.Fetch, l.wt
	at := time.Now()
	step := func(did string) {
		took := time.Since(at)
		pn.launchNote(fmt.Sprintf("%s (%.1f s)", did, took.Seconds()))
		l.steps = append(l.steps, fmt.Sprintf("%s %d ms", stage, took.Milliseconds()))
		at = time.Now()
	}

	stage = proto.SetupFetch
	pn.launchProgress(stage, "Fetching "+wt.Base)
	d.changed()
	if err := d.fetchPR(ctx, r, f.Remote, f.Number, f.Head, f.CrossRepo, l.fresh); err != nil {
		return stage, err
	}
	step("Fetched " + wt.Base)
	d.setStage(t, stage, proto.SetupDone, wt.Base)

	stage = proto.SetupCheckout
	pn.launchProgress(stage, "Checking out "+wt.Branch)
	d.setStage(t, stage, proto.SetupRunning, "")
	if r.HasBranch(wt.Branch) || taken(wt.Path) {
		// Made since the launch picked it: not the launch's to undo.
		return stage, fmt.Errorf("%s was made meanwhile", wt.Branch)
	}
	if proto.Within(wt.Path, wt.Main) {
		if err := r.Exclude("/" + strings.SplitN(worktreeDir, "/", 2)[0] + "/"); err != nil {
			d.log.Printf("excluding %s: %v", worktreeDir, err)
		}
	}
	if err := ctx.Err(); err != nil {
		return stage, err
	}
	pn.mu.Lock()
	l.made = true
	pn.mu.Unlock()
	d.save()
	// Without its files it takes a moment, and isn't canceled: git, killed
	// in it, leaves the worktree locked.
	if err := d.addLaunched(context.WithoutCancel(ctx), r, l); err != nil {
		// It made none, or found another's there: nothing to undo.
		pn.mu.Lock()
		l.made = false
		pn.mu.Unlock()
		return stage, err
	}
	wr, err := git.Open(ctx, wt.Path)
	if err != nil {
		return stage, err
	}
	var told time.Time
	hook, err := wr.FillWorktree(ctx, func(line string) {
		if !strings.Contains(line, "%") || time.Since(told) < 250*time.Millisecond {
			return
		}
		told = time.Now()
		short, _, _ := strings.Cut(strings.Join(strings.Fields(line), " "), " (")
		pn.launchProgress(stage, short)
		d.setStage(t, stage, proto.SetupRunning, short)
	})
	if err != nil {
		return stage, err
	}
	if hook != nil && ctx.Err() == nil {
		d.log.Printf("post-checkout hook in %s: %v", wt.Path, hook)
		// A git older than 2.36 has no way to run it, nor tells of one.
		if !strings.Contains(hook.Error(), "not a git command") {
			pn.launchNote("The post-checkout hook failed: " + plain(hook.Error()))
		}
	}
	d.copyIncluded(ctx, r, wt.Path)
	if err := ctx.Err(); err != nil {
		return stage, err
	}
	step("Checked out " + wt.Branch)
	d.log.Printf("worktree %s added on %s from %q", wt.Path, wt.Branch, wt.Base)
	d.setStage(t, stage, proto.SetupDone, "")

	if git.HasSubmodules(wt.Path) {
		stage = proto.SetupSubmodules
		pn.launchProgress(stage, "Updating submodules")
		d.updateSubmodules(t)
		if err := ctx.Err(); err != nil {
			return stage, err
		}
		step("Updated submodules")
	}
	script, err := loadSetupScript(wt.Path, wt.Main)
	d.mu.Lock()
	t.setScript(script, err)
	d.mu.Unlock()
	return stage, nil
}

// addLaunched adds the worktree of l, without its files, and sets where
// its branch pushes. Both write the repository's configuration, which git
// fails to while another does: one launch at a time.
func (d *Daemon) addLaunched(ctx context.Context, r git.Repo, l *launch) error {
	d.launchMu.Lock()
	defer d.launchMu.Unlock()
	if err := r.AddWorktree(ctx, l.wt.Path, l.wt.Branch, l.wt.Base, "--no-checkout"); err != nil {
		return err
	}
	if c := l.p.Create; c.PushBranch != "" {
		if err := r.SetPushTarget(ctx, l.wt.Branch, c.PushRemote, c.PushBranch); err != nil {
			d.log.Printf("pushing %s to %s/%s: %v", l.wt.Branch, c.PushRemote, c.PushBranch, err)
		}
	}
	return nil
}

// startLaunched ends the launch of pane pn by starting its shell, as
// create starts a session's in a worktree.
func (d *Daemon) startLaunched(pn *pane, l *launch) error {
	// runSetup looks for the script's terminal once this returned.
	first := d.setupFirst(l.wt.Path, l.p.Create)
	pn.mu.Lock()
	// A close or cancel until here undoes the launch; one from here on is
	// of a session in its worktree, as any other's.
	if err := l.setup.ctx.Err(); err != nil {
		pn.mu.Unlock()
		return err
	}
	at := pn.info.Launch
	pn.launch, pn.info.Launch = nil, nil
	pn.info.Message, pn.info.Command = "", first.Command
	pn.setStatus(proto.Idle) // not unread: the work goes on, the agent's
	pn.mu.Unlock()
	err := pn.start(first.Command, first.Env)
	pn.mu.Lock()
	closed, proc := pn.closed, pn.proc
	if err != nil {
		pn.launch, pn.info.Launch = l, at
	}
	pn.mu.Unlock()
	if closed && proc != nil {
		proc.Close() // it closed as the shell started, too soon to end it
	}
	d.git.poke(l.wt.Path)
	d.changed()
	return err
}

// undoLaunch removes the worktree and the branch l made, if any: its own,
// as nothing ran in it.
func (d *Daemon) undoLaunch(pn *pane, l *launch) {
	pn.mu.Lock()
	made := l.made
	pn.mu.Unlock()
	if !made {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	wt := l.wt
	if err := d.removeWorktree(ctx, wt.Main, wt.Path, wt.Branch, wt.Base, nil); err != nil {
		d.log.Printf("undoing the review's worktree %s: %v", wt.Path, err)
	}
	// Its base may have moved on, which would have kept the branch.
	if r, err := git.Open(ctx, wt.Main); err == nil && r.HasBranch(wt.Branch) {
		if _, err := r.DeleteBranch(ctx, wt.Branch, true); err != nil {
			d.log.Printf("undoing the review's branch %s: %v", wt.Branch, err)
		}
	}
	pn.mu.Lock()
	l.made = false
	pn.mu.Unlock()
	d.save()
}

// restoreLaunch gives a restored pane the launch it had, failed: one that
// kerod ended in the middle of is undone, not gone on with.
func (d *Daemon) restoreLaunch(pn *pane, sl savedLaunch) {
	l := &launch{p: sl.Params, wt: sl.Worktree, made: sl.Made, cancel: func() {}, done: make(chan struct{})}
	pn.launch = l
	if sl.Error == "" {
		sl.Error = "Kero stopped before the worktree was ready"
	}
	pn.launchFailed(sl.Stage, sl.Error, sl.Error)
	go func() {
		defer close(l.done)
		d.undoLaunch(pn, l)
	}()
}

// cancelLaunch cancels the launch of session ref, when its worktree isn't
// ready, or failed to be; false for a session with none.
func (d *Daemon) cancelLaunch(ref string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.findSessionLocked(ref)
	return s != nil && slices.ContainsFunc(s.panes, func(pn *pane) bool {
		pn.mu.Lock()
		defer pn.mu.Unlock()
		if pn.launch != nil {
			pn.launch.cancel()
		}
		return pn.launch != nil
	})
}

// launchingLocked tells that the worktree of s isn't made, or failed to
// be; d.mu is held.
func launchingLocked(s *session) bool {
	return slices.ContainsFunc(s.panes, func(pn *pane) bool {
		pn.mu.Lock()
		defer pn.mu.Unlock()
		return pn.launch != nil
	})
}

// quitting tells that kerod ends.
func (d *Daemon) quitting() bool {
	select {
	case <-d.quit:
		return true
	default:
		return false
	}
}

// stopLaunches ends the git of the launches under way, as kerod ends, so
// that none fills a worktree that the next kerod removes.
func (d *Daemon) stopLaunches() {
	var ends []chan struct{}
	d.mu.Lock()
	for _, pn := range d.panes {
		pn.mu.Lock()
		if pn.launch != nil {
			pn.launch.cancel()
			ends = append(ends, pn.launch.done)
		}
		pn.mu.Unlock()
	}
	d.mu.Unlock()
	late := time.After(3 * time.Second)
	for _, done := range ends {
		select {
		case <-done:
		case <-late:
			return
		}
	}
}

// logLaunch writes how long each part of a launch took, up to its agent
// being seen in the pane, for a minute at most.
func (d *Daemon) logLaunch(pn *pane, l *launch, started time.Time) {
	output, agent := "none", "none seen"
	for time.Since(started) < time.Minute {
		time.Sleep(20 * time.Millisecond)
		pn.mu.Lock()
		info, closed := pn.info, pn.closed
		pn.mu.Unlock()
		if output == "none" && info.Activity >= started.UnixMilli() {
			output = fmt.Sprintf("%d ms", info.Activity-started.UnixMilli())
		}
		if info.Agent != "" {
			agent = fmt.Sprintf("%s after %d ms", info.Agent, time.Since(started).Milliseconds())
		}
		if closed || info.Agent != "" {
			break
		}
	}
	d.log.Printf("review of #%d: terminal open in %d ms; then %s; from the shell's start: first output %s, agent %s",
		l.p.Fetch.Number, l.opened.Milliseconds(), strings.Join(l.steps, ", "), output, agent)
}

// launchProgress shows what the pane's launch is at, in place of what it
// showed before.
func (s *pane) launchProgress(stage, line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.info.Launch == nil {
		return
	}
	// The state's readers share the last one: a new one takes its place.
	s.info.Launch = &proto.Launch{Phase: proto.SetupRunning, Stage: stage}
	s.info.Message = line
	if r := []rune(line); len(r) >= s.info.Cols {
		line = string(r[:s.info.Cols-1]) // a line that wraps can't be written over
	}
	s.say("2", line)
}

// launchNote leaves a line in place of the progress, for good.
func (s *pane) launchNote(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.say("2", line+"\n")
	}
}

// launchFailed ends the pane's launch at stage, for why, which the
// terminal says as said.
func (s *pane) launchFailed(stage, why, said string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.info.Launch = &proto.Launch{Phase: proto.SetupFailed, Stage: stage, Error: why}
	s.info.Message, s.info.ExitCode = why, 1
	s.say("31", said+"\n")
	s.say("2", "[The review didn't start. Restart tries again.]\n")
	s.setStatus(proto.Exited)
	if !s.viewed() {
		s.info.Unread = true
	}
}

// say writes text, in the style of an SGR code, over the terminal's last
// line; s.mu is held.
func (s *pane) say(sgr, text string) {
	text, ends := strings.CutSuffix(text, "\n")
	end := ""
	if ends {
		end = "\r\n"
	}
	s.term.Feed([]byte("\r\x1b[2K\x1b[0;" + sgr + "m" + strings.ReplaceAll(text, "\n", "\r\n") + "\x1b[0m" + end))
	s.dirty = true
	s.frame()
}

// plain is what git said, without the control characters a remote or a
// hook may have put in it.
func plain(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (r < 0x20 || r >= 0x7f && r < 0xa0) {
			return -1
		}
		return r
	}, s))
}
