package cli

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"kero/internal/proto"
)

func TestProjectRowsJSON(t *testing.T) {
	now := time.Unix(1000000, 0)
	st := proto.State{Projects: []proto.Project{
		{ID: "recent", Name: "API", Dir: "/api", EmptySince: now.UnixMilli()},
		{ID: "manual", EmptySince: now.UnixMilli(), Inactive: true},
		{ID: "aged", EmptySince: now.Add(-8 * 24 * time.Hour).UnixMilli()},
		{ID: "busy"}, {ID: "older-daemon"},
	}, Sessions: []proto.Session{{Project: "busy"}, {Project: "busy"}, {}}}
	b, err := json.Marshal(projectRows(st, now))
	if err != nil {
		t.Fatal(err)
	}
	var old []proto.Project
	if err := json.Unmarshal(b, &old); err != nil || !reflect.DeepEqual(old, st.Projects) {
		t.Fatalf("project fields/order changed: %s", b)
	}
	var got []map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct {
		section   string
		count     float64
		candidate bool
	}{
		{"active", 0, true}, {"inactive", 0, false}, {"inactive", 0, false}, {"active", 2, false}, {"active", 0, false},
	} {
		r := got[i]
		if r["section"] != want.section || r["sessionCount"] != want.count || r["canMarkInactive"] != want.candidate {
			t.Errorf("row %d = %v, want %v", i, r, want)
		}
	}
}

type fakeProjectRPC struct {
	calls []proto.ProjectInactiveParams
	err   error
}

func (c *fakeProjectRPC) Call(method string, params, _ any) error {
	if method != "project.setInactive" {
		panic("unexpected RPC: " + method)
	}
	c.calls = append(c.calls, params.(proto.ProjectInactiveParams))
	return c.err
}

func TestProjectsSectionCommands(t *testing.T) {
	st := proto.State{Projects: []proto.Project{{ID: "aaa1", Name: "API"}, {ID: "aaa2", Name: "Docs"}}}
	refused := errors.New("project has sessions") // including one opened since the state snapshot
	for _, tc := range []struct {
		sub             string
		args            []string
		id              string
		rpcErr, wantErr error
	}{
		{"inactive", []string{"api"}, "aaa1", nil, nil},
		{"active", []string{"aaa2"}, "aaa2", nil, nil},
		{"inactive", []string{"Docs"}, "aaa2", refused, refused},
		{"inactive", []string{"aaa"}, "", nil, errNotFound},
		{"active", []string{"other-host-project"}, "", nil, errNotFound},
		{"inactive", nil, "", nil, errUsage},
		{"inactive", []string{""}, "", nil, errUsage},
		{"inactive", []string{"api", "--force"}, "", nil, errUsage},
		{"active", []string{"api", "Docs"}, "", nil, errUsage},
	} {
		c := &fakeProjectRPC{err: tc.rpcErr}
		err := projectsCmd(c, st, tc.sub, tc.args)
		if !errors.Is(err, tc.wantErr) {
			t.Errorf("%s %q: got %v, want %v", tc.sub, tc.args, err, tc.wantErr)
		}
		var want []proto.ProjectInactiveParams
		if tc.id != "" {
			want = append(want, proto.ProjectInactiveParams{ID: tc.id, Inactive: tc.sub == "inactive"})
		}
		if !slices.Equal(c.calls, want) {
			t.Errorf("%s %q: calls %v, want %v", tc.sub, tc.args, c.calls, want)
		}
	}
}

func TestMoveIndex(t *testing.T) {
	for _, tc := range []struct {
		from, n int
		where   string
		want    int
	}{
		{2, 4, "top", 0},
		{0, 4, "bottom", 3},
		{0, 4, "Last", 3},
		{2, 4, "up", 1},
		{0, 4, "up", 0},
		{2, 4, "down", 3},
		{3, 4, "down", 3},
		{3, 4, "1", 0},
		{0, 4, "3", 2},
		{0, 4, "99", 3},
	} {
		got, err := moveIndex(tc.from, tc.n, tc.where)
		if err != nil || got != tc.want {
			t.Errorf("from %d of %d, %q: %d, %v; want %d", tc.from, tc.n, tc.where, got, err, tc.want)
		}
	}
	for _, where := range []string{"0", "-1", "middle", ""} {
		if _, err := moveIndex(1, 4, where); !errors.Is(err, errUsage) {
			t.Errorf("%q: %v, want a usage error", where, err)
		}
	}
}

type recordRPC struct {
	methods []string
	params  []proto.ProjectParams
}

func (c *recordRPC) Call(method string, params, _ any) error {
	c.methods = append(c.methods, method)
	c.params = append(c.params, params.(proto.ProjectParams))
	return nil
}

func TestProjectsDirCommands(t *testing.T) {
	st := proto.State{Projects: []proto.Project{{ID: "aaa1", Name: "API"}}}
	dir := t.TempDir()
	c := &recordRPC{}
	for _, sub := range []string{"add-dir", "remove-dir"} {
		if ok, err := projectsWithArgs(c, st, []string{sub, "api", dir}); !ok || err != nil {
			t.Fatalf("%s: handled %v, %v", sub, ok, err)
		}
	}
	if want := []string{"project.addDir", "project.removeDir"}; !slices.Equal(c.methods, want) {
		t.Errorf("methods %q, want %q", c.methods, want)
	}
	for _, p := range c.params {
		if p.ID != "aaa1" || p.Dir != dir {
			t.Errorf("params %+v, want aaa1 and %q", p, dir)
		}
	}
	if _, err := projectsWithArgs(c, st, []string{"add-dir", "api"}); !errors.Is(err, errUsage) {
		t.Errorf("add-dir without a folder: %v", err)
	}
}
