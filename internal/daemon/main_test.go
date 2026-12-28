package daemon

import (
	"bufio"
	"encoding/json"
	"net"
	"testing"

	"kero/internal/proto"
	"kero/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// A stream attaches to the pane it names alone, never to another whose id,
// or session's, starts the same: it would type into it and size it.
func TestAttachTakesWholeID(t *testing.T) {
	d := testDaemon(t)
	pn := quietAgent(t, d, "claude")
	id := pn.info.ID
	here, there := net.Pipe()
	defer here.Close()
	go func() {
		defer there.Close()
		d.serveAttach(there, bufio.NewReader(there), proto.Hello{Kind: "attach", Session: id[:1]}, proto.Welcome{Version: proto.Version})
	}()
	var w proto.Welcome
	if err := json.NewDecoder(here).Decode(&w); err != nil {
		t.Fatal(err)
	}
	if w.Error == "" {
		t.Errorf("%q attached to pane %s", id[:1], id)
	}
}
