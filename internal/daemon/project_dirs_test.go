package daemon

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kero/internal/proto"
)

func projectDirCall(t *testing.T, d *Daemon, method, id, dir string) (proto.Project, error) {
	t.Helper()
	raw, _ := json.Marshal(proto.ProjectParams{ID: id, Dir: dir})
	res, err := d.call(nil, method, raw)
	if err != nil {
		return proto.Project{}, err
	}
	return res.(proto.Project), nil
}

// A project's additional directories: one spelled two ways is listed
// once, the project's own isn't, a missing one or an unknown project
// fails, the list outlives kerod, and a directory since deleted still
// comes out.
func TestProjectAddDir(t *testing.T) {
	d := projectDaemon(t)
	own, extra := t.TempDir(), t.TempDir()
	p, err := createProject(t, d, proto.ProjectParams{Dir: own})
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{extra, extra + string(os.PathSeparator), filepath.Join(extra, "."), own} {
		if _, err := projectDirCall(t, d, "project.addDir", p.ID, dir); err != nil {
			t.Fatalf("addDir %q: %v", dir, err)
		}
	}
	if got := d.state().Projects[0].Dirs; !slices.Equal(got, []string{extra}) {
		t.Fatalf("dirs %q, want [%q]", got, extra)
	}
	if _, err := projectDirCall(t, d, "project.addDir", p.ID, filepath.Join(extra, "missing")); err == nil {
		t.Error("added a missing directory")
	}
	if _, err := projectDirCall(t, d, "project.addDir", "nope", extra); err == nil {
		t.Error("added to an unknown project")
	}
	// A project by its folder is the same one still.
	if got, err := createProject(t, d, proto.ProjectParams{Dir: own}); err != nil || got.ID != p.ID {
		t.Errorf("project.create of its folder = %+v, %v", got, err)
	}

	d.saveState()
	restored := &Daemon{dir: d.dir, changeCh: make(chan struct{}, 1), saveCh: make(chan struct{}, 1)}
	restored.viewed.Store(new(string))
	restored.restore()
	if got := restored.state().Projects[0].Dirs; !slices.Equal(got, []string{extra}) {
		t.Fatalf("restored dirs %q", got)
	}
	if err := os.RemoveAll(extra); err != nil {
		t.Fatal(err)
	}
	got, err := projectDirCall(t, restored, "project.removeDir", p.ID, extra)
	if err != nil || len(got.Dirs) != 0 || len(restored.state().Projects[0].Dirs) != 0 {
		t.Errorf("removeDir of a deleted directory = %+v, %v", got, err)
	}
	if _, err := projectDirCall(t, restored, "project.removeDir", p.ID, extra); err == nil || !strings.Contains(err.Error(), extra) {
		t.Errorf("removeDir of an unlisted directory: %v", err)
	}
}

// A removal resolves its path as an addition does: from ~ and relative.
func TestProjectRemoveDirResolves(t *testing.T) {
	d := projectDaemon(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if proto.Home() != home {
		t.Skipf("home %q isn't the test's", proto.Home())
	}
	p, err := createProject(t, d, proto.ProjectParams{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sdk", "web"} {
		os.Mkdir(filepath.Join(home, name), 0o700)
		if _, err := projectDirCall(t, d, "project.addDir", p.ID, "~/"+name); err != nil {
			t.Fatal(err)
		}
	}
	if got := d.state().Projects[0].Dirs; !slices.Equal(got, []string{filepath.Join(home, "sdk"), filepath.Join(home, "web")}) {
		t.Fatalf("dirs %q", got)
	}
	if _, err := projectDirCall(t, d, "project.removeDir", p.ID, "~/sdk"); err != nil {
		t.Errorf("removeDir ~/sdk: %v", err)
	}
	t.Chdir(home)
	if _, err := projectDirCall(t, d, "project.removeDir", p.ID, "web"); err != nil {
		t.Errorf("removeDir of a relative path: %v", err)
	}
	if got := d.state().Projects[0].Dirs; len(got) != 0 {
		t.Errorf("dirs left %q", got)
	}
}

// A session in an additional directory joins its project; a project whose
// own folder is as long a match wins.
func TestProjectForAdditionalDir(t *testing.T) {
	d := projectDaemon(t)
	main, sdk := filepath.Join(t.TempDir(), "main"), filepath.Join(t.TempDir(), "sdk")
	d.projects = []proto.Project{{ID: "main", Name: "main", Dir: main, Dirs: []string{sdk}}}
	if got := d.projectFor("", filepath.Join(sdk, "pkg")); got != "main" {
		t.Errorf("a folder in the additional directory went to %q", got)
	}
	d.projects = append(d.projects, proto.Project{ID: "sdk", Name: "sdk", Dir: sdk})
	if got := d.projectFor("", filepath.Join(sdk, "pkg")); got != "sdk" {
		t.Errorf("with a project of its own, the folder went to %q", got)
	}
	d.projects[1].Dir = filepath.Dir(sdk)
	if got := d.projectFor("", filepath.Join(sdk, "pkg")); got != "main" {
		t.Errorf("a longer additional directory lost to %q", got)
	}
}

// With a pane in repository A and Dir in repository B, the pull request
// calls and a pull request's file act on B.
func TestPRDirWinsOverPane(t *testing.T) {
	d := testDaemon(t)
	a := gitRepo(t)
	runGit(t, a, "remote", "add", "origin", "https://github.com/me/main.git")
	b := gitRepo(t)
	bare := filepath.Join(t.TempDir(), "b.git")
	runGit(t, b, "init", "-q", "--bare", bare)
	runGit(t, b, "remote", "add", "up", bare)
	runGit(t, b, "remote", "add", "origin", "https://github.com/me/other.git")
	runGit(t, b, "switch", "-q", "-c", "fix")
	os.WriteFile(filepath.Join(b, "fix.txt"), []byte("fix\n"), 0o644)
	runGit(t, b, "add", "-A")
	runGit(t, b, "commit", "-q", "-m", "fix")
	runGit(t, b, "push", "-q", "up", "fix")
	runGit(t, b, "switch", "-q", "main")
	rev := func(r string) string {
		out, err := exec.Command("git", "-C", b, "rev-parse", r).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	from, to := rev("main"), rev("fix")

	s, err := d.create(proto.CreateParams{Dir: a})
	if err != nil {
		t.Fatal(err)
	}
	pane := s.Panes[0].ID

	raw, _ := json.Marshal(proto.PRFetchParams{Pane: pane, Dir: b, Remote: "up", Number: 3, Head: "fix"})
	if _, err := d.call(nil, "pr.fetch", raw); err != nil {
		t.Fatalf("pr.fetch: %v", err)
	}
	if err := exec.Command("git", "-C", b, "rev-parse", "--verify", "refs/remotes/up/fix").Run(); err != nil {
		t.Error("pr.fetch didn't fetch into Dir's repository")
	}

	tg, err := d.reviewTargetOf(context.Background(), proto.PRReviewParams{Pane: pane, Dir: b, Number: 3})
	if err != nil || tg.slug != "me/other" {
		t.Errorf("review target %q, %v, want me/other", tg.slug, err)
	}

	txt, err := d.gitText(proto.GitParams{Pane: pane, Dir: b, Base: "rev", Path: "fix.txt", From: from, To: to})
	if err != nil || txt.New != "fix\n" {
		t.Errorf("git.file of Dir's pull request = %+v, %v", txt, err)
	}
}

// A pull request call for an additional directory, as the app sends it
// (Dir, no Pane), fails when that directory isn't a repository on GitHub
// any more, rather than act on another repository's pull request of the
// same number.
func TestPRDirStrict(t *testing.T) {
	d := testDaemon(t)
	main := gitRepo(t)
	runGit(t, main, "remote", "add", "origin", "https://github.com/me/main.git")
	if _, err := d.create(proto.CreateParams{Dir: main}); err != nil {
		t.Fatal(err)
	}
	plain := gitRepo(t) // a repository with no remote on GitHub
	for _, dir := range []string{filepath.Join(t.TempDir(), "gone"), t.TempDir(), plain} {
		for method, params := range map[string]any{
			"pr.action": proto.PRActionParams{Dir: dir, Remote: "origin", Number: 31},
			"pr.review": proto.PRReviewParams{Op: "get", Dir: dir, Remote: "origin", Number: 31},
			"pr.guide":  proto.PRGuideParams{Op: "get", Dir: dir, Remote: "origin", Number: 31},
			"pr.thread": proto.PRThreadParams{Dir: dir, Remote: "origin", Number: 31, Thread: "t"},
		} {
			raw, _ := json.Marshal(params)
			if res, err := d.call(nil, method, raw); err == nil {
				t.Errorf("%s of %s = %+v, want an error", method, dir, res)
			} else if strings.Contains(err.Error(), "me/main") {
				t.Errorf("%s of %s reached the pane's repository: %v", method, dir, err)
			}
		}
	}
}
