package daemon

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"kero/internal/proto"
)

func agyPane(t *testing.T, d *Daemon) *pane {
	t.Helper()
	pn := claudePane(t, d, "conv")
	pn.mu.Lock()
	pn.info.Agent = "agy"
	pn.info.AgentSession = &proto.AgentSession{Agent: "agy", ID: "conv"}
	pn.mu.Unlock()
	return pn
}

// agyStop ends agy's turn as its Stop hook tells it, and is the message it
// goes on with.
func agyStop(t *testing.T, d *Daemon, take bool) string {
	t.Helper()
	c := &controlConn{done: make(chan struct{})}
	defer close(c.done)
	text := agyStopOn(t, d, c, take)
	if _, err := d.call(c, "pane.taken", nil); err != nil {
		t.Fatal(err)
	}
	return text
}

func agyStopOn(t *testing.T, d *Daemon, c *controlConn, take bool) string {
	t.Helper()
	raw, _ := json.Marshal(proto.TurnParams{Agent: "agy", Session: "conv", BySession: true, End: proto.TurnDone, Take: take, At: time.Now().UnixMilli()})
	v, err := d.call(c, "pane.turn", raw)
	if err != nil {
		t.Fatal(err)
	}
	return v.(proto.TurnResult).Message
}

// Messages a hook took and didn't give, as agy ended it past its timeout,
// wait again, before what came since, and the prompt is free for them.
func TestAgyHookEndsBeforeGiving(t *testing.T) {
	d := testDaemon(t)
	pn := agyPane(t, d)
	declare(pn, proto.Record{State: "working", App: "antigravity"})
	send := func(text string) {
		t.Helper()
		if res, err := d.agentSend(proto.AgentSendParams{To: "p1", Text: text}); err != nil || res.State != "queued" {
			t.Fatalf("sent %+v, %v", res, err)
		}
	}
	send("first")
	c := &controlConn{done: make(chan struct{})}
	if got := agyStopOn(t, d, c, true); !strings.Contains(got, "first") {
		t.Fatalf("took %q", got)
	}
	if ready(pn) {
		t.Error("ready while its hook has a message")
	}
	send("second")
	close(c.done)
	for end := time.Now().Add(5 * time.Second); queued(d, "p1") != 2; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d messages wait", queued(d, "p1"))
		}
	}
	for end := time.Now().Add(5 * time.Second); !ready(pn); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("its prompt is not free again")
		}
	}
	d.mail.mu.Lock()
	first := d.mail.out["p1"][0].text
	d.mail.mu.Unlock()
	if !strings.Contains(first, "first") {
		t.Errorf("%q waits first", first)
	}
}

// Of two panes with one conversation, a turn's end is of the one its hook
// runs in.
func TestTurnPaneOfHook(t *testing.T) {
	d := testDaemon(t)
	pn := agyPane(t, d)
	pn.shellPID = os.Getppid()
	other, err := newPane(d, "s2", proto.Pane{ID: "p2", Agent: "agy", Status: proto.Idle, Cols: 80, Rows: 24, AgentSession: &proto.AgentSession{Agent: "agy", ID: "conv"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.term.Close() })
	d.mu.Lock()
	d.panes["p2"] = other
	d.mu.Unlock()
	for range 20 {
		if got, err := d.turnPane(proto.TurnParams{PID: os.Getpid(), Agent: "agy", Session: "conv"}); err != nil || got != pn {
			t.Fatalf("not the hook's pane: %v", err)
		}
	}
}

// What waits for a working agy goes with its turn's end, once, and leaves
// its prompt taken; the user's own words wait for the prompt, with what
// came before them.
func TestAgyTakesMailAtTurnEnd(t *testing.T) {
	d := testDaemon(t)
	pn := agyPane(t, d)
	declare(pn, proto.Record{State: "working", App: "antigravity"})
	send := func(text string, user bool) {
		t.Helper()
		if res, err := d.agentSend(proto.AgentSendParams{To: "p1", Label: "orchestrator", Text: text, User: user}); err != nil || res.State != "queued" {
			t.Fatalf("sent %+v, %v", res, err)
		}
	}
	send("first", false)
	send("second", false)
	if got := agyStop(t, d, false); got != "" {
		t.Fatalf("a hook that takes none got %q", got)
	}
	declare(pn, proto.Record{State: "working", App: "antigravity"})
	hookPrompted(t, d)
	got := agyStop(t, d, true)
	if !strings.Contains(got, "first") || !strings.Contains(got, "second") {
		t.Fatalf("took %q", got)
	}
	if ready(pn) {
		t.Error("ready, though it goes on with its messages")
	}
	if n := queued(d, "p1"); n != 0 {
		t.Errorf("%d messages still wait", n)
	}

	send("third", false)
	send("the user's", true)
	if got := agyStop(t, d, true); got != "" {
		t.Errorf("the hook took the user's words: %q", got)
	}
}

// An agy that said it waits on a permission or a login gets no message at
// its turn's end, which would have it go on without.
func TestAgyBlockHoldsMail(t *testing.T) {
	for _, kind := range []string{"permission", "auth"} {
		d := testDaemon(t)
		pn := agyPane(t, d)
		block := proto.Record{State: "blocked", Kind: kind}
		declare(pn, block)
		pn.mu.Lock()
		pn.records = map[string]proto.Record{"b": block}
		pn.mu.Unlock()
		if res, err := d.agentSend(proto.AgentSendParams{To: "p1", Text: "go on"}); err != nil || res.State != "queued" {
			t.Fatalf("%s: sent %+v, %v", kind, res, err)
		}
		if got := agyStop(t, d, true); got != "" || queued(d, "p1") != 1 {
			t.Errorf("%s: took %q, %d wait", kind, got, queued(d, "p1"))
		}
	}
}

// A hook no pane's shell runs is of an agy outside Kero, not of the one
// pane that has an agy.
func TestAgyOutsideKero(t *testing.T) {
	d := testDaemon(t)
	agyPane(t, d)
	if pn, _ := d.agentPane(0, "agy", ""); pn != nil {
		t.Errorf("taken for pane %s's", pn.info.ID)
	}
}

func hookPrompted(t *testing.T, d *Daemon) {
	t.Helper()
	raw, _ := json.Marshal(proto.TurnParams{Agent: "agy", Session: "conv", BySession: true, At: time.Now().UnixMilli()})
	if _, err := d.call(nil, "pane.prompted", raw); err != nil {
		t.Fatal(err)
	}
}

// agy's prompt is free once its turn ended, though its background tasks
// keep its status working.
func TestAgyPromptFreeWhileBackgroundWorks(t *testing.T) {
	d := testDaemon(t)
	pn := agyPane(t, d)
	declare(pn, proto.Record{State: "working", App: "antigravity"})
	if ready(pn) {
		t.Fatal("ready in its turn")
	}
	agyStop(t, d, true)
	if !ready(pn) {
		t.Error("not ready after its turn, its background tasks still working")
	}
}

func TestAgyTitle(t *testing.T) {
	for in, want := range map[string]string{
		"1 needs you · Antigravity CLI · Fix the login": "Fix the login",
		"Antigravity CLI · Fix the login":               "Fix the login",
		"2 need you · Antigravity CLI":                  "Antigravity CLI",
		"Notes on Antigravity CLI · part 2":             "Notes on Antigravity CLI · part 2",
	} {
		if got := proto.CleanTitle(in); got != want {
			t.Errorf("%q is %q, want %q", in, got, want)
		}
	}
	if !genericTitle(proto.CleanTitle("Antigravity CLI"), "agy") {
		t.Error("agy's name is a conversation's title")
	}
}

func TestAgyKnown(t *testing.T) {
	if a := detectAgent("agy.exe", []string{`C:\Users\a\AppData\Local\agy\bin\agy.exe`}); a != "agy" {
		t.Errorf("agy.exe is %q", a)
	}
	got := agentResume(&proto.AgentSession{Agent: "agy", ID: "ed069757-2a11-4dc7-81d1-e5d0c4d92e3a"})
	if strings.Join(got, " ") != "agy --conversation ed069757-2a11-4dc7-81d1-e5d0c4d92e3a" {
		t.Errorf("resumes with %q", got)
	}
}
