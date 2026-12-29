package daemon

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"kero/internal/git"
	"kero/internal/github"
	"kero/internal/proto"
)

// fakeStackTool is gh stack as an update runs it: of the pair it is given,
// it puts the upper branch on the lower, from where the lower was.
const fakeStackTool = `#!/bin/sh
[ "$1" = stack ] || { echo "gh was asked for $*" >&2; exit 1; }
rec="$(git rev-parse --git-common-dir)/fake-stack"
case "$2 $3" in
"--version "*) echo 0.3.0 ;;
"init "*) git rev-parse "$5" > "$rec"; echo "$5" >> "$rec" ;;
"rebase --no-trunk") { read old; read low; } < "$rec"; git rebase -q --onto "$low" "$old" >/dev/null 2>&1 || exit 3 ;;
"rebase --continue") git rebase --continue >/dev/null 2>&1 || exit 3 ;;
"rebase --abort") git rebase --abort ;;
"unstack "*) rm "$rec" ;;
*) echo "✗ no $*"; exit 1 ;;
esac
`

// stackRepo is a clone of a repository with a stack on main: a (#1), b (#2)
// and c (#3), each one commit of a file of its name, all pushed; tool puts
// gh there. KERO_GH_STACK=1 takes the real one, with its extension.
type stackRepo struct {
	*testing.T
	d    *Daemon
	r    git.Repo
	work string
	up   string
}

func newStackRepo(t *testing.T) stackRepo {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("gh as a shell script")
	}
	d := testDaemon(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull) // no rewriting of remotes, nor a user's hooks
	for _, k := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+k+"_NAME", "t")
		t.Setenv("GIT_"+k+"_EMAIL", "t@t")
	}
	if os.Getenv("KERO_GH_STACK") == "" {
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(fakeStackTool), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	work := gitRepo(t)
	up := filepath.Join(t.TempDir(), "up.git")
	runGit(t, work, "init", "-q", "--bare", up)
	runGit(t, work, "branch", "-M", "main")
	runGit(t, work, "remote", "add", "origin", up)
	runGit(t, work, "push", "-q", "-u", "origin", "main")
	runGit(t, work, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	r, err := git.Open(context.Background(), work)
	if err != nil {
		t.Fatal(err)
	}
	s := stackRepo{t, d, r, work, up}
	for _, b := range []string{"a", "b", "c"} {
		runGit(t, work, "checkout", "-q", "-b", b)
		s.commit(work, b+".txt", "of "+b+"\n", "add "+b)
		runGit(t, work, "push", "-q", "-u", "origin", b)
	}
	runGit(t, work, "checkout", "-q", "main")
	return s
}

func (s stackRepo) commit(dir, file, text, msg string) {
	s.Helper()
	os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644)
	runGit(s.T, dir, "add", "-A")
	runGit(s.T, dir, "commit", "-q", "-m", msg)
}

// out is git's answer in dir.
func (s stackRepo) out(dir string, args ...string) string {
	s.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	b, err := cmd.Output()
	if err != nil {
		s.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(b))
}

// other is another clone, as a colleague's.
func (s stackRepo) other() string {
	s.Helper()
	dir := filepath.Join(s.TempDir(), "other")
	runGit(s.T, s.work, "clone", "-q", s.up, dir)
	return dir
}

// github is the stack as GitHub has it, states by the layers' order.
func (s stackRepo) github(states ...string) github.Stack {
	s.Helper()
	st := github.Stack{Number: 9, Base: "main"}
	for i, b := range []string{"a", "b", "c"} {
		l := github.Layer{Number: i + 1, Head: b, HeadOID: s.out(s.up, "rev-parse", b), State: "OPEN", MergeState: "CLEAN"}
		if i < len(states) {
			l.State = states[i]
		}
		st.Layers = append(st.Layers, l)
	}
	return st
}

func (s stackRepo) update(st github.Stack, p proto.PRStackUpdateParams) (proto.PRStackUpdated, error) {
	return s.d.updateStack(context.Background(), s.r, "origin", github.Repo{Host: "github.com", Owner: "me", Name: "demo"}, st, p)
}

// refs are the branches here, or on the remote.
func (s stackRepo) refs(dir string) string {
	return s.out(dir, "for-each-ref", "--format=%(refname:short) %(objectname)", "refs/heads")
}

// log is a branch's commits beyond main, the oldest first.
func (s stackRepo) log(dir, branch string) string {
	return strings.ReplaceAll(s.out(dir, "log", "--reverse", "--format=%s", "main.."+branch), "\n", ", ")
}

// clean checks that an update left nothing behind.
func (s stackRepo) clean() {
	s.Helper()
	if refs := s.refs(s.work); strings.Contains(refs, updatePrefix) {
		s.Errorf("throwaway branches stay:\n%s", refs)
	}
	if wts := s.out(s.work, "worktree", "list"); strings.Contains(wts, "kero-update") {
		s.Errorf("the update's worktree stays:\n%s", wts)
	}
	if _, err := os.Stat(updateFile(s.r)); err == nil {
		s.Error("the update's record stays")
	}
}

// A lower pull request that was amended takes those above with it, here
// and on GitHub, and only their own commits.
func TestStackUpdate(t *testing.T) {
	s := newStackRepo(t)
	runGit(t, s.work, "checkout", "-q", "a")
	os.WriteFile(filepath.Join(s.work, "a.txt"), []byte("better\n"), 0o644)
	runGit(t, s.work, "commit", "-q", "-a", "--amend", "-m", "add a better")
	// c is checked out in a worktree of its own, whose files follow.
	wt := filepath.Join(t.TempDir(), "c")
	runGit(t, s.work, "worktree", "add", "-q", wt, "c")

	res, err := s.update(s.github(), proto.PRStackUpdateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Pushed, []string{"a", "b", "c"}) || !slices.Equal(res.Moved, []string{"b", "c"}) {
		t.Errorf("updated %+v", res)
	}
	if got := s.log(s.up, "c"); got != "add a better, add b, add c" {
		t.Errorf("GitHub's c is %q", got)
	}
	if s.refs(s.up) != s.refs(s.work) {
		t.Errorf("GitHub has\n%s\nand here\n%s", s.refs(s.up), s.refs(s.work))
	}
	if b, _ := os.ReadFile(filepath.Join(wt, "a.txt")); string(b) != "better\n" || s.out(wt, "status", "--porcelain") != "" {
		t.Errorf("c's worktree has a.txt %q, status %q", b, s.out(wt, "status", "--porcelain"))
	}
	s.clean()

	// Nothing left to do.
	if res, err = s.update(s.github(), proto.PRStackUpdateParams{}); err != nil || len(res.Pushed)+len(res.Moved) != 0 {
		t.Errorf("updated again: %+v, %v", res, err)
	}
}

// Commits that only GitHub has stay: those of a branch behind here are
// taken; where both sides have their own, nothing changes.
func TestStackUpdateKeepsGitHubs(t *testing.T) {
	s := newStackRepo(t)
	o := s.other()
	runGit(t, o, "checkout", "-q", "a")
	s.commit(o, "colleague.txt", "theirs\n", "a colleague's")
	runGit(t, o, "push", "-q", "origin", "a")

	if _, err := s.update(s.github(), proto.PRStackUpdateParams{}); err != nil {
		t.Fatal(err)
	}
	if got := s.log(s.up, "c"); got != "add a, a colleague's, add b, add c" {
		t.Errorf("GitHub's c is %q", got)
	}
	if s.refs(s.up) != s.refs(s.work) {
		t.Errorf("GitHub has\n%s\nand here\n%s", s.refs(s.up), s.refs(s.work))
	}

	runGit(t, o, "fetch", "-q")
	runGit(t, o, "checkout", "-q", "-B", "b", "origin/b")
	s.commit(o, "more.txt", "theirs\n", "more of theirs")
	runGit(t, o, "push", "-q", "origin", "b")
	runGit(t, s.work, "checkout", "-q", "b")
	s.commit(s.work, "mine.txt", "mine\n", "mine")
	here, there := s.refs(s.work), s.refs(s.up)
	_, err := s.update(s.github(), proto.PRStackUpdateParams{})
	if err == nil || !strings.Contains(err.Error(), "more of theirs") {
		t.Errorf("both sides have commits: %v", err)
	}
	if s.refs(s.work) != here || s.refs(s.up) != there {
		t.Error("branches changed")
	}
	s.clean()
}

// Once the lowest was squashed into main, the rest goes on main without
// its commits.
func TestStackUpdateMerged(t *testing.T) {
	s := newStackRepo(t)
	st := s.github("MERGED")
	o := s.other()
	runGit(t, o, "merge", "-q", "--squash", "origin/a")
	runGit(t, o, "commit", "-q", "-m", "a squashed (#1)")
	runGit(t, o, "push", "-q", "origin", "main")

	if _, err := s.update(st, proto.PRStackUpdateParams{}); err != nil {
		t.Fatal(err)
	}
	if got := s.log(s.up, "c"); got != "add b, add c" {
		t.Errorf("GitHub's c is %q beyond main", got)
	}
	s.clean()
}

// A conflict leaves every branch as it was, unless it is kept, to resolve
// and go on with, or to abort.
func TestStackUpdateConflict(t *testing.T) {
	s := newStackRepo(t)
	runGit(t, s.work, "checkout", "-q", "a")
	s.commit(s.work, "c.txt", "a's own\n", "a takes c.txt")
	runGit(t, s.work, "checkout", "-q", "main")
	here, there := s.refs(s.work), s.refs(s.up)
	same := func(when string) {
		t.Helper()
		if s.refs(s.work) != here || s.refs(s.up) != there {
			t.Errorf("%s: branches changed to\n%s", when, s.refs(s.work))
		}
		s.clean()
	}

	res, err := s.update(s.github(), proto.PRStackUpdateParams{})
	if err != nil || res.Conflict == nil {
		t.Fatalf("no conflict: %+v, %v", res, err)
	}
	if c := res.Conflict; c.Number != 3 || c.Onto != "b" || !slices.Equal(c.Files, []string{"c.txt"}) || c.Path != "" {
		t.Errorf("conflict %+v", c)
	}
	same("undone")

	keep := proto.PRStackUpdateParams{Keep: true}
	if res, err = s.update(s.github(), keep); err != nil || res.Conflict == nil || res.Conflict.Path == "" {
		t.Fatalf("not kept: %+v, %v", res, err)
	}
	if _, err := s.update(s.github(), keep); err == nil || !strings.Contains(err.Error(), "--continue") {
		t.Errorf("another update over it: %v", err)
	}
	// The two calls look for a repository on GitHub, which none is asked.
	runGit(t, s.work, "remote", "add", "hub", "https://github.com/me/demo")
	s.d.projects = []proto.Project{{ID: "p", Name: "work", Dir: s.work}}
	on := func(op string) (proto.PRStackUpdated, error) {
		return s.d.prStackUpdate(proto.PRStackUpdateParams{PRStackParams: proto.PRStackParams{Dir: s.work}, Op: op, Keep: true})
	}
	if _, err := on("abort"); err != nil {
		t.Fatal(err)
	}
	same("aborted")

	if res, err = s.update(s.github(), keep); err != nil || res.Conflict == nil {
		t.Fatalf("not kept: %+v, %v", res, err)
	}
	path := res.Conflict.Path
	if res, err = on("continue"); err == nil && res.Conflict == nil {
		t.Fatalf("went on over a conflict: %+v", res)
	}
	os.WriteFile(filepath.Join(path, "c.txt"), []byte("both\n"), 0o644)
	runGit(t, path, "add", "c.txt")
	if res, err = on("continue"); err != nil || res.Conflict != nil {
		t.Fatalf("continued: %+v, %v", res, err)
	}
	if got := s.out(s.up, "show", "c:c.txt"); got != "both" {
		t.Errorf("GitHub's c.txt is %q", got)
	}
	if got := s.log(s.up, "c"); got != "add a, a takes c.txt, add b, add c" {
		t.Errorf("GitHub's c is %q", got)
	}
	s.clean()
}

// Uncommitted work in a branch's worktree keeps the update from starting,
// and so does a push that GitHub refuses from moving anything here.
func TestStackUpdateRefuses(t *testing.T) {
	s := newStackRepo(t)
	runGit(t, s.work, "checkout", "-q", "a")
	s.commit(s.work, "a2.txt", "2\n", "a again")
	runGit(t, s.work, "checkout", "-q", "b")
	os.WriteFile(filepath.Join(s.work, "b.txt"), []byte("unsaved\n"), 0o644)
	here, there := s.refs(s.work), s.refs(s.up)
	if _, err := s.update(s.github(), proto.PRStackUpdateParams{}); err == nil || !strings.Contains(err.Error(), "uncommitted changes") {
		t.Errorf("dirty: %v", err)
	}
	runGit(t, s.work, "checkout", "-q", "b.txt")
	hook := filepath.Join(s.up, "hooks", "update")
	os.MkdirAll(filepath.Dir(hook), 0o755)
	os.WriteFile(hook, []byte("#!/bin/sh\n[ \"$1\" != refs/heads/c ]\n"), 0o755)
	if _, err := s.update(s.github(), proto.PRStackUpdateParams{}); err == nil || !strings.Contains(err.Error(), "pushing the stack") {
		t.Errorf("refused push: %v", err)
	}
	if s.refs(s.work) != here || s.refs(s.up) != there {
		t.Errorf("branches changed: GitHub has\n%s\nand here\n%s", s.refs(s.up), s.refs(s.work))
	}
	s.clean()
}

// The stacks shown are GitHub's, with what builds on top of them here, and
// chains of branches that someone has checked out; a new branch is on top
// of its own before its first commit.
func TestJoinStacks(t *testing.T) {
	s := newStackRepo(t)
	ctx := context.Background()
	shown := func(open []github.Layer, stacks ...github.Stack) string {
		t.Helper()
		ls, err := localStacks(ctx, s.r, "refs/remotes/origin/main", "main")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, st := range joinStacks(ctx, s.r, "origin", "main", open, stacks, ls) {
			var layers []string
			for _, l := range st.Layers {
				name := l.Head
				if l.Number != 0 {
					name += "#"
				}
				if l.Loose {
					name += "?"
				}
				layers = append(layers, name)
			}
			out = append(out, st.Base+": "+strings.Join(layers, " "))
		}
		return strings.Join(out, "; ")
	}
	// Old branches no one works on are no stack.
	if got := shown(nil); got != "" {
		t.Errorf("branches alone: %q", got)
	}
	runGit(t, s.work, "checkout", "-q", "-b", "d", "c")
	if err := s.r.SetStackOn(ctx, "d", "c"); err != nil {
		t.Fatal(err)
	}
	if got := shown(nil); got != "main: a b c d" {
		t.Errorf("with d checked out: %q", got)
	}
	gh := s.github()
	open := gh.Layers
	open[1].Base, open[2].Base, open[0].Base = "a", "b", "main"
	if got := shown(open, gh); got != "main: a# b# c# d" {
		t.Errorf("GitHub's stack: %q", got)
	}
	if got := shown(open); got != "main: a#? b#? c#? d" {
		t.Errorf("not linked: %q", got)
	}
	two := gh
	two.Layers = two.Layers[:2]
	if got := shown(open, two); got != "main: a# b# c#? d" {
		t.Errorf("c not in it: %q", got)
	}
}

// Opening a stack pushes its branches at once, then makes each pull request
// into the one below. Where one fails, those made are linked, and the rest
// goes on top of them on the next try.
func TestStackOpen(t *testing.T) {
	t.Setenv("KERO_GH_STACK", "") // this one's gh is never the real one
	s := newStackRepo(t)
	runGit(t, s.work, "push", "-q", "origin", ":a", ":b", ":c")
	bin := t.TempDir()
	log := filepath.Join(bin, "log")
	os.WriteFile(filepath.Join(bin, "gh"), []byte(`#!/bin/sh
echo "$* <$(cat)>" >> `+log+`
case "$*" in
*"--head b "*) [ -f `+bin+`/ok ] || { echo "a rule says no" >&2; exit 1; }; echo https://github.com/me/demo/pull/2 ;;
*"--head a "*) echo https://github.com/me/demo/pull/1 ;;
*"--head c "*) echo https://github.com/me/demo/pull/3 ;;
*) echo '{"data":{"repository":{}}}' ;;
esac
`), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	runGit(t, s.work, "remote", "set-url", "origin", "https://github.com/me/demo")
	runGit(t, s.work, "config", "remote.origin.pushurl", s.up)
	s.d.projects = []proto.Project{{ID: "p", Name: "work", Dir: s.work}}

	drafts, err := s.d.prStackDraft(proto.PRStackDraftParams{Dir: s.work, Base: "main", Branches: []string{"a", "b", "c"}})
	if err != nil || len(drafts) != 3 {
		t.Fatalf("drafts %+v, %v", drafts, err)
	}
	if d := drafts[1]; d.Branch != "b" || d.Base != "a" || d.Commits != 1 || d.Files != 1 || d.Title != "add b" {
		t.Errorf("draft of b %+v", d)
	}
	res, err := s.d.prStackOpen(proto.PRStackOpenParams{Dir: s.work, Base: "main", PRs: drafts})
	if err != nil || !slices.Equal(res.Numbers, []int{1}) || !strings.Contains(res.Error, "a rule says no") {
		t.Fatalf("opened %+v, %v", res, err)
	}
	if s.refs(s.up) != s.refs(s.work) {
		t.Errorf("pushed\n%s", s.refs(s.up))
	}
	os.WriteFile(filepath.Join(bin, "ok"), nil, 0o644)
	res, err = s.d.prStackOpen(proto.PRStackOpenParams{Dir: s.work, Base: "a", Below: []int{1}, PRs: drafts[1:]})
	if err != nil || !slices.Equal(res.Numbers, []int{2, 3}) || res.Error != "" {
		t.Fatalf("opened the rest %+v, %v", res, err)
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "--base b --head c") || !strings.Contains(string(b), `{"pull_requests":[1,2,3]}`) {
		t.Errorf("asked for\n%s", b)
	}
}

// A session on top of a pull request starts from its branch as fetched, is
// stacked on it, and pushes to a branch of its own, never to that one.
func TestStackOnTop(t *testing.T) {
	s := newStackRepo(t)
	ss, err := s.d.create(proto.CreateParams{Dir: s.work, Worktree: "next", Base: "origin/c", StackOn: "c"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.d.removeSession(ss.ID)
	ctx := context.Background()
	if on := s.r.StackOn(ctx, "next"); on != "c" || s.out(s.work, "rev-parse", "next") != s.out(s.up, "rev-parse", "c") {
		t.Errorf("next is on %q", on)
	}
	if remote, name, err := s.r.PushRemote(ctx, "next"); err != nil || remote != "origin" || name != "next" {
		t.Errorf("next pushes to %s/%s, %v", remote, name, err)
	}
}

// A merge names what it takes with it, exactly, and takes nothing that
// lacks what is below it.
func TestStackMerge(t *testing.T) {
	st := github.Stack{Layers: []github.Layer{{Number: 1, State: "MERGED"}, {Number: 2, State: "OPEN"}, {Number: 3, State: "OPEN"}, {Number: 4, State: "OPEN", Behind: true}}}
	for _, c := range []struct {
		op     string
		number int
		with   []int
		err    string
	}{
		{proto.PRActMerge, 2, nil, ""},
		{proto.PRActMerge, 2, []int{3}, "merges alone"},
		{proto.PRActMerge, 3, nil, "--with 2"},
		{proto.PRActMerge, 3, []int{2}, ""},
		{proto.PRActMerge, 3, []int{1, 2}, "--with 2"},
		{proto.PRActMerge, 4, []int{3, 2}, "update the stack first"},
		{proto.PRActMerge, 1, nil, "isn't open"},
		{proto.PRActAutoMerge, 2, nil, "auto-merge"},
	} {
		err := stackMerge(st, proto.PRActionParams{Op: c.op, Number: c.number, With: c.with})
		if c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s #%d with %v: %v, want %q", c.op, c.number, c.with, err, c.err)
		}
	}
}

// A review stays current over a rebase that kept what the pull request
// changes, and not over one that changed it.
func TestSameChange(t *testing.T) {
	s := newStackRepo(t)
	ctx := context.Background()
	was := s.out(s.work, "rev-parse", "b")
	runGit(t, s.work, "checkout", "-q", "a")
	s.commit(s.work, "a2.txt", "2\n", "a again")
	low := s.out(s.work, "rev-parse", "a")
	runGit(t, s.work, "rebase", "-q", "a", "b")
	moved := s.out(s.work, "rev-parse", "b")
	if !s.d.sameChange(ctx, s.r, "origin", "main", was, moved, low, nil) {
		t.Error("a rebase alone made the review outdated")
	}
	s.commit(s.work, "b.txt", "other\n", "change b")
	if s.d.sameChange(ctx, s.r, "origin", "main", was, s.out(s.work, "rev-parse", "b"), low, nil) {
		t.Error("another commit left the review current")
	}
	// One of its two commits dropped is another change.
	runGit(t, s.work, "checkout", "-q", "--detach", moved)
	s.commit(s.work, "x.txt", "x\n", "x")
	if s.d.sameChange(ctx, s.r, "origin", "main", s.out(s.work, "rev-parse", "HEAD"), moved, low, nil) {
		t.Error("a dropped commit left the review current")
	}
}

// The agent nearest a pull request hears of it, once per head, and that the
// stack needs an update after two looks alike, once.
func TestStackNews(t *testing.T) {
	st := proto.PRStack{Number: 9, Base: "main", Layers: []proto.PRLayer{
		{Number: 1, Head: "a", HeadOID: "a1", State: "OPEN", Checks: "failure"},
		{Number: 2, Head: "b", HeadOID: "b1", State: "OPEN", Behind: true},
		{Number: 3, Head: "c", HeadOID: "c1", State: "OPEN"},
	}}
	me, other := &proto.SessionPR{Slug: "me/demo", Number: 2}, &proto.SessionPR{Slug: "me/demo", Number: 3}
	worked := []int{2, 3}
	wt, msg := stackNews(me, st, worked, stackWatch{})
	if !strings.Contains(msg, "checks failed on pull request #1") || strings.Contains(msg, "needs an update") {
		t.Errorf("first look: %q", msg)
	}
	wt, msg = stackNews(me, st, worked, wt)
	if strings.Contains(msg, "checks failed") || !strings.Contains(msg, "#2 lacks the newest commit of #1") {
		t.Errorf("second look: %q", msg)
	}
	if wt, msg = stackNews(me, st, worked, wt); msg != "" {
		t.Errorf("third look: %q", msg)
	}
	if _, msg = stackNews(other, st, worked, stackWatch{}); strings.Contains(msg, "#1 (") {
		t.Errorf("the one further up hears of #1 too: %q", msg)
	}
}
