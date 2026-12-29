package github

import (
	"context"
	"os"
	"strings"
	"testing"
)

const stackAnswer = `{"data":{"repository":{"s0":{"stack":{"number":9,"baseRefName":"main","entries":{"nodes":[` +
	`{"position":2,"pullRequest":{"number":12,"state":"OPEN","headRefName":"b","commits":{"nodes":[{"commit":{"statusCheckRollup":{"state":"FAILURE"}}}]}}},` +
	`{"position":1,"pullRequest":{"number":11,"state":"OPEN","headRefName":"a","commits":{"nodes":[]}}}]}}}}}}`

// A stack is read from the bottom up, whatever order GitHub answers in,
// and a layer that lacks the one below's newest commit is Behind.
func TestStackOf(t *testing.T) {
	fakeGH(t, `case "$*" in
*compare*) echo '{"data":{"repository":{"c0":{"baseRef":{"compare":{"behindBy":2}}}}}}' ;;
*) echo '`+stackAnswer+`' ;;
esac
`)
	s, err := StackOf(context.Background(), t.TempDir(), Repo{Host: "github.com", Owner: "me", Name: "demo"}, 12)
	if err != nil || s == nil {
		t.Fatalf("stack %+v, %v", s, err)
	}
	if s.Number != 9 || s.Base != "main" || len(s.Layers) != 2 {
		t.Fatalf("stack %+v", s)
	}
	if a, b := s.Layers[0], s.Layers[1]; a.Number != 11 || a.Behind || a.Checks != "" || b.Number != 12 || !b.Behind || b.Checks != "failure" {
		t.Errorf("layers %+v", s.Layers)
	}
	// None on a GitHub Enterprise Server, which isn't asked.
	if s, err := StackOf(context.Background(), t.TempDir(), Repo{Host: "git.acme.com", Owner: "me", Name: "demo"}, 12); s != nil || err != nil {
		t.Errorf("a server's stack %+v, %v", s, err)
	}
}

// Linking makes a stack, or puts what isn't in the lowest's on top of it.
func TestLinkStack(t *testing.T) {
	r := Repo{Host: "github.com", Owner: "me", Name: "demo"}
	last := func(log string) string {
		b, _ := os.ReadFile(log)
		calls := strings.Split(strings.TrimSpace(string(b)), "\n")
		return calls[len(calls)-1]
	}
	log := fakeGH(t, `echo '{"data":{"repository":{}}}'`)
	if err := LinkStack(context.Background(), t.TempDir(), r, []int{11, 12}); err != nil {
		t.Fatal(err)
	}
	if c := last(log); !strings.Contains(c, "POST repos/me/demo/stacks --input -") || !strings.Contains(c, `{"pull_requests":[11,12]}`) {
		t.Errorf("made by %q", c)
	}
	log = fakeGH(t, `case "$*" in
*compare*) echo '{"data":{"repository":{}}}' ;;
*) echo '`+stackAnswer+`' ;;
esac
`)
	if err := LinkStack(context.Background(), t.TempDir(), r, []int{11, 12, 13}); err != nil {
		t.Fatal(err)
	}
	if c := last(log); !strings.Contains(c, "repos/me/demo/stacks/9/add") || !strings.Contains(c, `{"pull_requests":[13]}`) {
		t.Errorf("added by %q", c)
	}
}

// A stack's merge is asked for once and followed until GitHub is done, or
// says why it isn't; one under way already is followed too.
func TestMergeStack(t *testing.T) {
	r := Repo{Host: "github.com", Owner: "me", Name: "demo"}
	for _, c := range []struct {
		name, put, get string
		queued         bool
		err            string
	}{
		{"merged", `echo '{"status":"pending","details":{"uuid":"u1"}}'`, `echo '{"status":"merged","details":{}}'`, false, ""},
		{"queued", `echo '{"status":"enqueued","details":{}}'`, `exit 1`, true, ""},
		{"failed", `echo '{"status":"pending","details":{"uuid":"u1"}}'`, `echo '{"status":"failed","details":{"message":"a rule says no"}}'`, false, "a rule says no"},
		{"under way", `echo '{"details":{"uuid":"u1","expected_head_sha":"h1"}}'; echo 'gh: pending (HTTP 409)' >&2; exit 1`, `echo '{"status":"merged","details":{}}'`, false, ""},
		{"under way of another commit", `echo '{"details":{"uuid":"u1","expected_head_sha":"h0"}}'; echo 'gh: pending (HTTP 409)' >&2; exit 1`, `exit 1`, false, "409"},
		{"refused", `echo '{"message":"not mergeable"}'; echo 'gh: not mergeable (HTTP 400)' >&2; exit 1`, `exit 1`, false, "not mergeable"},
	} {
		t.Run(c.name, func(t *testing.T) {
			log := fakeGH(t, `case "$*" in
*"PUT repos/me/demo/pulls/12/merge-async"*) `+c.put+` ;;
*pulls/12/merge-async/u1*) `+c.get+` ;;
*) exit 9 ;;
esac
`)
			queued, err := MergeStack(context.Background(), t.TempDir(), r, 12, Merge{Method: MethodSquash, Head: "h1"})
			if queued != c.queued || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
				t.Errorf("queued %v, %v", queued, err)
			}
			b, _ := os.ReadFile(log)
			if strings.Count(string(b), "PUT") != 1 || !strings.Contains(string(b), `{"merge_method":"squash","sha":"h1"}`) {
				t.Errorf("asked by %s", b)
			}
		})
	}
}
