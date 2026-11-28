package main

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
	"kero/locales"
)

func TestInactiveWeek(t *testing.T) {
	now := time.Now().Truncate(time.Millisecond)
	g := group{project: proto.Project{ID: "p", EmptySince: now.Add(-7 * 24 * time.Hour).UnixMilli()}}
	if g.inactive(now) || !g.inactive(now.Add(time.Millisecond)) {
		t.Fatal("wrong seven-day boundary")
	}
	g.project.EmptySince = 0
	if g.inactive(now) {
		t.Fatal("unknown age classified as inactive")
	}
	g.project.Inactive = true
	if !g.inactive(now) {
		t.Fatal("manual move ignored")
	}
	g.sessions = []*proto.Session{{ID: "s"}}
	if g.inactive(now) {
		t.Fatal("project with an open session classified as inactive")
	}
}

func inactiveApp(t *testing.T) (*App, <-chan proto.ProjectInactiveParams) {
	t.Helper()
	a := testApp(t)
	a.local().conn = connReady
	since := time.Now().Add(-time.Hour).UnixMilli()
	a.st.Projects = append(a.st.Projects,
		proto.Project{ID: "p2", Name: "beta", Dir: "/tmp/beta", EmptySince: since},
		proto.Project{ID: "p3", Name: "gamma", Dir: "/tmp/gamma", EmptySince: since},
	)
	return a, recordSectionMoves(t, a.local())
}

func TestInactiveProjectLaunch(t *testing.T) {
	a, _ := inactiveApp(t)
	a.project("p3").Inactive = true
	a.prefs.InactiveOpen = true
	tt := ui.NewTester(a.view, 1100, 640)
	tt.Frame()
	r, ok := tt.Find("gamma")
	if !ok {
		t.Fatal("missing inactive project")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if err := tt.Click(locales.NewSessionIn("gamma")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.newAsk == nil || a.newAsk.p.Project != "p3" {
		t.Fatal("+ did not target the inactive project")
	}
}

func recordSectionMoves(t *testing.T, h *host) <-chan proto.ProjectInactiveParams {
	t.Helper()
	moves := make(chan proto.ProjectInactiveParams, 4)
	h.cl, _ = projectClient(t, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "project.move":
			t.Errorf("section drop reordered projects on %q: %s", h.label(), raw)
		case "project.setInactive":
			var p proto.ProjectInactiveParams
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, err
			}
			moves <- p
		}
		return true, nil
	})
	return moves
}

func dragSectionProject(t *testing.T, tt *ui.Tester, source, dest string) {
	t.Helper()
	r, ok := tt.Find(source)
	if !ok {
		t.Fatalf("missing %s: %q", source, tt.Texts())
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(x, y)
	tt.Move(x+12, y)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	tt.Frame()
	r, ok = tt.Find(dest)
	if !ok {
		t.Fatalf("missing drop target %s: %q", dest, tt.Texts())
	}
	x, y = r.X+r.W/2, r.Y+r.H/2
	tt.Move(x, y)
	tt.Frame()
	tt.Frame()
	tt.Release(x, y)
	tt.Frame()
	tt.Frame()
}

func wantSectionMove(t *testing.T, moves <-chan proto.ProjectInactiveParams, id string, inactive bool) {
	t.Helper()
	want := proto.ProjectInactiveParams{ID: id, Inactive: inactive}
	select {
	case got := <-moves:
		if got != want {
			t.Fatalf("got move %+v, want %+v", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("missing move %+v", want)
	}
}

func TestInactiveSidebarDrag(t *testing.T) {
	a, moves := inactiveApp(t)
	tt := ui.NewTester(a.view, 1100, 640)
	tt.SetDark(true)
	tt.Frame()
	dragSectionProject(t, tt, "gamma", "Inactive")
	wantSectionMove(t, moves, "p3", true)
	a.project("p3").Inactive = true
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("gamma"); ok {
		t.Fatal("inactive project visible before expansion")
	}
	if err := tt.Click("Inactive"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	shot(t, tt, "inactive-projects")
	dragSectionProject(t, tt, "gamma", "Active projects")
	wantSectionMove(t, moves, "p3", false)
	a.project("p3").Inactive = false
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("gamma"); !ok {
		t.Fatal("restored project missing")
	}
}

func toggleInactive(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click("Inactive"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
}

func wantProjectVisible(t *testing.T, tt *ui.Tester, name string, visible bool) {
	t.Helper()
	if _, found := tt.Find(name); found != visible {
		t.Fatalf("%q visible = %t, want %t; texts %q", name, found, visible, tt.Texts())
	}
}

func TestInactiveGroupDrops(t *testing.T) {
	a, moves := inactiveApp(t)
	a.project("p1").Name = "alpha"
	a.project("p2").Inactive = true
	a.prefs.InactiveOpen = true
	tt := ui.NewTester(a.view, 1100, 640)
	tt.Frame()

	dragSectionProject(t, tt, "gamma", "beta")
	wantSectionMove(t, moves, "p3", true)
	// Reflect the daemon's reply before inspecting the sidebar.
	a.project("p3").Inactive = true
	tt.Frame()
	toggleInactive(t, tt)
	wantProjectVisible(t, tt, "gamma", false)
	toggleInactive(t, tt)
	dragSectionProject(t, tt, "gamma", "alpha")
	wantSectionMove(t, moves, "p3", false)
	a.project("p3").Inactive = false
	tt.Frame()
	toggleInactive(t, tt)
	wantProjectVisible(t, tt, "beta", false)
	wantProjectVisible(t, tt, "gamma", true)
}

func TestInactiveRestoreWithoutActiveGroup(t *testing.T) {
	a, moves := inactiveApp(t)
	a.st.Sessions, a.selected = nil, ""
	for i := range a.st.Projects {
		a.st.Projects[i].EmptySince = time.Now().Add(-14 * 24 * time.Hour).UnixMilli()
	}
	a.prefs.InactiveOpen = true
	tt := ui.NewTester(a.view, 1100, 640)
	tt.Frame()
	dragSectionProject(t, tt, "gamma", "Active projects")
	wantSectionMove(t, moves, "p3", false)
	// Restoring an automatically inactive project resets its empty clock.
	a.project("p3").EmptySince = time.Now().UnixMilli()
	tt.Frame()
	toggleInactive(t, tt)
	wantProjectVisible(t, tt, "beta", false)
	wantProjectVisible(t, tt, "gamma", true)
}

func addRemoteProject(t *testing.T, a *App, emptySince int64) <-chan proto.ProjectInactiveParams {
	t.Helper()
	h := &host{name: "buildbox", loaded: true, conn: connReady}
	a.hosts = append(a.hosts, h)
	a.mergeState(h, proto.State{Projects: []proto.Project{
		{ID: "r1", Name: "remote-repo", Dir: "/srv/repo", EmptySince: emptySince},
	}})
	return recordSectionMoves(t, h)
}

func TestInactiveHostRouting(t *testing.T) {
	a, localMoves := inactiveApp(t)
	a.project("p2").Inactive = true
	a.prefs.InactiveOpen = true
	remoteMoves := addRemoteProject(t, a, time.Now().UnixMilli())
	tt := ui.NewTester(a.view, 1100, 640)
	tt.Frame()

	// An opposite-section group belonging to another host is not a target.
	dragSectionProject(t, tt, "remote-repo", "beta")
	select {
	case got := <-localMoves:
		t.Fatalf("cross-host drop sent local move %+v", got)
	case got := <-remoteMoves:
		t.Fatalf("cross-host drop sent remote move %+v", got)
	case <-time.After(100 * time.Millisecond):
	}

	// The shared section header must route each move to the source's daemon.
	dragSectionProject(t, tt, "remote-repo", "Inactive")
	wantSectionMove(t, remoteMoves, "r1", true)
	dragSectionProject(t, tt, "gamma", "Inactive")
	wantSectionMove(t, localMoves, "p3", true)
}

func TestInactiveOlderHost(t *testing.T) {
	a, localMoves := inactiveApp(t)
	a.project("p2").Inactive = true          // Keep the section header available as a drop target.
	remoteMoves := addRemoteProject(t, a, 0) // An older daemon omits EmptySince.
	tt := ui.NewTester(a.view, 1100, 640)
	tt.Frame()
	if err := tt.RightClick("remote-repo"); err != nil {
		t.Fatal(err)
	}
	if menu := tt.Menu(); slices.Contains(menu, locales.SidebarMoveToInactive()) {
		t.Fatalf("older host offered a section move: %q", menu)
	}
	tt.CloseMenu()
	tt.Frame()
	dragSectionProject(t, tt, "remote-repo", "Inactive")
	select {
	case got := <-remoteMoves:
		t.Fatalf("older host received unsupported move %+v", got)
	case got := <-localMoves:
		t.Fatalf("local host received older host's move %+v", got)
	case <-time.After(100 * time.Millisecond):
	}
	wantProjectVisible(t, tt, "remote-repo", true)
}
