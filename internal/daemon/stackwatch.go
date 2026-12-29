package daemon

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"kero/internal/git"
	"kero/internal/github"
	"kero/internal/proto"
)

// The watch of a stack: a session's pull request is watched with those of
// its stack that no session works on, and its agent told when the stack
// needs an update. kerod never updates one by itself.

// stack returns the stack a session's pull request is in, as it stands
// with the branches here; nil for none, or for none known.
func (w *prWatcher) stack(ctx context.Context, dir string, link *proto.SessionPR, repo github.Repo) *proto.PRStack {
	s, err := github.StackOf(ctx, dir, repo, link.Number)
	if err != nil {
		w.d.log.Printf("the stack of %s#%d: %v", link.Slug, link.Number, err)
	}
	if s == nil {
		return nil
	}
	r, err := git.Open(ctx, dir)
	if err != nil || link.Remote == "" {
		// Linked by hand from elsewhere: nothing here to be stale.
		return &proto.PRStack{Number: s.Number, Base: s.Base, Layers: protoLayers(*s)}
	}
	ps := protoStack(ctx, r, link.Remote, *s, w.d.branchesOnly(ctx, r))
	return &ps
}

func protoLayers(s github.Stack) []proto.PRLayer {
	var out []proto.PRLayer
	for _, l := range s.Layers {
		out = append(out, layerOf(l))
	}
	return out
}

// stackOwner is the pull request whose session hears of number's: its own
// when it has one, else the nearest above it, whose branch has its
// commits, else the nearest below; 0 for none.
func stackOwner(open []proto.PRLayer, worked []int, number int) int {
	at := slices.IndexFunc(open, func(l proto.PRLayer) bool { return l.Number == number })
	for i := at; i >= 0 && i < len(open); i++ {
		if slices.Contains(worked, open[i].Number) {
			return open[i].Number
		}
	}
	for i := at - 1; i >= 0; i-- {
		if slices.Contains(worked, open[i].Number) {
			return open[i].Number
		}
	}
	return 0
}

// stackNews is what the agent on link's pull request is to hear of its
// stack, "" for nothing, and the watch's state after it: checks that
// failed on a pull request it hears of besides its own; and, once two
// looks found the same, as a push of several branches takes a moment, that
// those it hears of need an update.
func stackNews(link *proto.SessionPR, s proto.PRStack, worked []int, wt stackWatch) (stackWatch, string) {
	open := s.Open()
	mine := func(n int) bool { return stackOwner(open, worked, n) == link.Number }
	wt.Failed = maps.Clone(wt.Failed)
	var parts []string
	for _, l := range open {
		if l.Number == link.Number || l.Checks != "failure" || !mine(l.Number) || wt.Failed[l.Number] == l.HeadOID {
			continue
		}
		if wt.Failed == nil {
			wt.Failed = map[int]string{}
		}
		wt.Failed[l.Number] = l.HeadOID
		parts = append(parts, fmt.Sprintf("Kero PR watch: checks failed on pull request #%d (%s, branch %s), which is in the stack of your #%d. Look at what failed (gh pr checks %d --repo %s) and, if its changes caused it, fix it on %s, then run kero pr stack update.",
			l.Number, l.URL, l.Head, link.Number, l.Number, link.Slug, l.Head))
	}
	var moves, state, why []string
	below := ""
	for _, l := range s.Outdated() {
		if mine(l.Number) {
			moves = append(moves, fmt.Sprintf("#%d", l.Number))
		}
	}
	for _, l := range open {
		state = append(state, l.HeadOID)
		switch {
		case l.Behind:
			why = append(why, fmt.Sprintf("#%d lacks the newest commit of %s, the one below it", l.Number, below))
		case l.Stale:
			why = append(why, fmt.Sprintf("GitHub has a newer %s than this repository, as after a merge below it", l.Head))
		}
		below = fmt.Sprintf("#%d", l.Number)
	}
	if len(moves) == 0 {
		wt.Seen, wt.Update = "", ""
		return wt, strings.Join(parts, "\n\n")
	}
	now := strings.Join(append(state, why...), " ")
	if now == wt.Seen && now != wt.Update {
		wt.Update = now
		parts = append(parts, fmt.Sprintf("Kero PR watch: the stack of pull request #%d (%s) needs an update: %s. Commit your work, then run kero pr stack update, which puts each branch back on the one below and pushes them. Don't use gh stack sync or push, which can replace commits that only GitHub has.",
			link.Number, link.Slug, strings.Join(why, "; ")))
	}
	wt.Seen = now
	return wt, strings.Join(parts, "\n\n")
}
