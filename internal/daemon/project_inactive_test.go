package daemon

import (
	"encoding/json"
	"io"
	"log"
	"os"
	"testing"
	"time"

	"kero/internal/proto"
	"kero/internal/settings"
)

func inactiveDaemon(t *testing.T) *Daemon {
	d := projectDaemon(t)
	d.log = log.New(io.Discard, "", 0)
	d.panes = map[string]*pane{}
	return d
}

func startProjectSession(t *testing.T, d *Daemon, project string) proto.Session {
	t.Helper()
	s, err := d.create(proto.CreateParams{Project: project, URL: "about:blank"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func projectByID(t *testing.T, d *Daemon, id string) proto.Project {
	t.Helper()
	for _, p := range d.state().Projects {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no project %s", id)
	return proto.Project{}
}

func setInactive(d *Daemon, id string, inactive bool) error {
	raw, _ := json.Marshal(proto.ProjectInactiveParams{ID: id, Inactive: inactive})
	_, err := d.call(nil, "project.setInactive", raw)
	return err
}

func reloaded(t *testing.T, d *Daemon) *Daemon {
	t.Helper()
	d.saveState()
	r := &Daemon{dir: d.dir, saveCh: make(chan struct{}, 1), log: d.log, panes: map[string]*pane{}}
	r.viewed.Store(new(string))
	r.restore()
	return r
}

// A new project is empty from its creation; its first session stops the
// clock and its last one's close starts it again.
func TestProjectEmptySinceFollowsSessions(t *testing.T) {
	d := inactiveDaemon(t)
	before := time.Now().UnixMilli()
	p, err := createProject(t, d, proto.ProjectParams{Name: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if p.EmptySince < before || p.EmptySince > time.Now().UnixMilli() || p.Inactive {
		t.Fatalf("new project = %+v, want EmptySince from its creation", p)
	}
	s1 := startProjectSession(t, d, p.ID)
	s2 := startProjectSession(t, d, p.ID)
	if got := projectByID(t, d, p.ID); got.EmptySince != 0 {
		t.Fatalf("project with sessions has EmptySince %d, want 0", got.EmptySince)
	}
	if err := d.removeSession(s1.ID); err != nil {
		t.Fatal(err)
	}
	if got := projectByID(t, d, p.ID); got.EmptySince != 0 {
		t.Fatalf("project with a session left has EmptySince %d, want 0", got.EmptySince)
	}
	closed := time.Now().UnixMilli()
	if err := d.removePane(s2.Panes[0].ID, "by test"); err != nil {
		t.Fatal(err)
	}
	if got := projectByID(t, d, p.ID); got.EmptySince < closed {
		t.Fatalf("after the last close EmptySince = %d, want from %d", got.EmptySince, closed)
	}
}

// A session moved to another project stops that one's clock and starts
// the clock of the one it left.
func TestProjectEmptySinceFollowsMovedSession(t *testing.T) {
	d := inactiveDaemon(t)
	a, _ := createProject(t, d, proto.ProjectParams{Name: "a"})
	b, _ := createProject(t, d, proto.ProjectParams{Name: "b"})
	if err := setInactive(d, b.ID, true); err != nil {
		t.Fatal(err)
	}
	s1 := startProjectSession(t, d, a.ID)
	if got := projectByID(t, d, a.ID); got.EmptySince != 0 {
		t.Fatalf("a with a session = %+v", got)
	}
	moved := time.Now().UnixMilli()
	if err := d.move(proto.MoveParams{ID: s1.ID, Project: b.ID, Index: -1}); err != nil {
		t.Fatal(err)
	}
	if got := projectByID(t, d, a.ID); got.EmptySince < moved {
		t.Errorf("a after its session left = %+v, want its clock from %d", got, moved)
	}
	if got := projectByID(t, d, b.ID); got.EmptySince != 0 || got.Inactive {
		t.Errorf("b after a session came = %+v, want live and not inactive", got)
	}
}

// No broadcaster or save loop runs in this fixture. A visit and departure
// between snapshots must still clear a manually inactive project and start
// a fresh empty interval, rather than leave its original one running.
func TestProjectRoundTripBetweenSnapshots(t *testing.T) {
	d := inactiveDaemon(t)
	a, _ := createProject(t, d, proto.ProjectParams{Name: "a"})
	b, _ := createProject(t, d, proto.ProjectParams{Name: "b"})
	s := startProjectSession(t, d, a.ID)
	// Seed an old empty interval without depending on clock resolution.
	if _, err := d.setProjectInactive(proto.ProjectInactiveParams{ID: b.ID}, 1); err != nil {
		t.Fatal(err)
	}
	if err := setInactive(d, b.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := d.move(proto.MoveParams{ID: s.ID, Project: b.ID}); err != nil {
		t.Fatal(err)
	}
	left := time.Now().UnixMilli()
	if err := d.move(proto.MoveParams{ID: s.ID, Project: a.ID}); err != nil {
		t.Fatal(err)
	}
	if got := projectByID(t, d, b.ID); got.Inactive || got.EmptySince < left {
		t.Fatalf("after round trip: inactive=%v emptySince=%d; want active and empty since departure (>= %d)", got.Inactive, got.EmptySince, left)
	}
}

// project.setInactive refuses a project with sessions; a manual inactive
// outlives kerod, its first session clears it, and taking it out restarts
// its clock.
func TestProjectSetInactive(t *testing.T) {
	d := inactiveDaemon(t)
	p, _ := createProject(t, d, proto.ProjectParams{Name: "a"})
	if err := setInactive(d, "nope", true); err == nil {
		t.Error("setInactive of an unknown project succeeded")
	}
	s1 := startProjectSession(t, d, p.ID)
	if err := setInactive(d, p.ID, true); err == nil {
		t.Error("setInactive of a project with a session succeeded")
	}
	if got := projectByID(t, d, p.ID); got.Inactive {
		t.Errorf("refused project is inactive: %+v", got)
	}
	if err := d.removeSession(s1.ID); err != nil {
		t.Fatal(err)
	}
	empty := projectByID(t, d, p.ID).EmptySince
	if err := setInactive(d, p.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := projectByID(t, d, p.ID); !got.Inactive || got.EmptySince != empty {
		t.Errorf("inactive project = %+v, want Inactive with its clock %d kept", got, empty)
	}

	r := reloaded(t, d)
	if got := projectByID(t, r, p.ID); !got.Inactive || got.EmptySince != empty {
		t.Errorf("restored project = %+v, want Inactive with EmptySince %d", got, empty)
	}

	// Taking it out restarts its clock.
	old := int64(1)
	r.mu.Lock()
	r.projects[0].EmptySince = old
	r.mu.Unlock()
	if _, err := r.setProjectInactive(proto.ProjectInactiveParams{ID: p.ID}, 5000); err != nil {
		t.Fatal(err)
	}
	if got := projectByID(t, r, p.ID); got.Inactive || got.EmptySince != 5000 {
		t.Errorf("taken out = %+v, want not inactive, EmptySince 5000", got)
	}

	// Starting a session takes it out too.
	if err := setInactive(r, p.ID, true); err != nil {
		t.Fatal(err)
	}
	startProjectSession(t, r, p.ID)
	if got := projectByID(t, r, p.ID); got.Inactive || got.EmptySince != 0 {
		t.Errorf("with a session = %+v, want live", got)
	}
	// If sessions aren't restored, the project is empty again from this load.
	if err := settings.Set("restore-sessions", []string{"false"}); err != nil {
		t.Fatal(err)
	}
	r2 := reloaded(t, r)
	if got := projectByID(t, r2, p.ID); got.Inactive || got.EmptySince == 0 {
		t.Errorf("restored after a session = %+v, want not inactive, clock running", got)
	}
}

// A state.json of a kerod before EmptySince: its empty projects' clocks
// start on the first load, which saves them, and later loads keep them.
func TestProjectEmptySinceMigration(t *testing.T) {
	d := inactiveDaemon(t)
	old := `{"version":2,"projects":[{"id":"p1","name":"a"},{"id":"p2","name":"b","dir":"` +
		jsonEscape(t, t.TempDir()) + `"}],"sessions":[],"saved":1}`
	if err := os.WriteFile(d.statePath(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	before := time.Now().UnixMilli()
	r := &Daemon{dir: d.dir, saveCh: make(chan struct{}, 1), log: d.log, panes: map[string]*pane{}}
	r.viewed.Store(new(string))
	r.restore()
	select {
	case <-r.saveCh:
	default:
		t.Error("the migration asked for no save")
	}
	first := map[string]int64{}
	for _, p := range r.state().Projects {
		if p.EmptySince < before || p.EmptySince > time.Now().UnixMilli() {
			t.Errorf("migrated %+v, want EmptySince from this load", p)
		}
		first[p.ID] = p.EmptySince
	}
	if len(first) != 2 {
		t.Fatalf("migrated projects %v, want 2", first)
	}
	time.Sleep(5 * time.Millisecond)
	again := reloaded(t, r)
	select {
	case <-again.saveCh:
		t.Error("a load with every clock running asked for a save")
	default:
	}
	for _, p := range again.state().Projects {
		if p.EmptySince != first[p.ID] {
			t.Errorf("reloaded %s EmptySince %d, want %d kept", p.ID, p.EmptySince, first[p.ID])
		}
	}
}

func jsonEscape(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b[1 : len(b)-1])
}
