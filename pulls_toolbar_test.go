package main

import (
	"fmt"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"kero/locales"
)

func TestFitRepoLabel(t *testing.T) {
	const slug = "FallDownTheSystem/kero"
	for _, tc := range []struct {
		label string
		room  int
		want  string
	}{
		{slug, 22, slug}, {slug, 14, "FallDown…/kero"}, {slug, 7, "F…/kero"},
		{slug, 6, "kero"}, {slug, 4, "kero"}, {slug, 3, "ker"}, {slug, 2, ""},
		{"org/go", 2, "go"}, {"кириллица", 3, "кир"}, {"кириллица", 2, ""},
	} {
		got := fitRepoLabel(tc.label, func(s string) bool { return utf8.RuneCountInString(s) <= tc.room })
		if got != tc.want {
			t.Errorf("fitRepoLabel(%q, %d) = %q, want %q", tc.label, tc.room, got, tc.want)
		}
	}
}

func TestReviewRepoToolbar(t *testing.T) {
	a := testApp(t)
	gitDemo(a)
	a.prefs.Side = sideReview
	pane, _ := a.changesPanes(&a.st.Sessions[0])
	ps := &a.side.pulls
	res := demoPulls()
	const slug = "FallDownTheSystem/kero"
	res.Repos[0].Slug = slug
	ps.key = pullsKey(a.hostOf(pane.ID), pane.Git.Root, ps.remote, ps.filter)
	ps.fetched, ps.res = time.Now(), &res
	tt := ui.NewTester(a.view, 1280, 720)
	for _, width := range []float32{440, 200, 250, 440} {
		a.prefs.RightWidth = width
		tt.Frame()
		tt.Frame()
		button, ok := tt.Find(slug)
		refresh, found := tt.Find(locales.PrsRefresh())
		if !ok || !found || button.W < 26 || button.X+button.W > refresh.X {
			t.Errorf("width %v: repository %v (found %v), refresh %v (found %v)", width, button, ok, refresh, found)
		}
		if newPR, ok := tt.Find(locales.PrsNew()); !ok || newPR.X+newPR.W > 1280 {
			t.Errorf("width %v: New Pull Request extends past the sidebar: %v", width, newPR)
		}
		tt.Move(button.X+button.W/2, button.Y+button.H/2)
		tt.Frame()
		shot(t, tt, fmt.Sprintf("review-repo-%g", width))
		if width == 200 && button.W != 28 {
			t.Errorf("narrow repository hover width = %v, want 28", button.W)
		}
		if width == 440 && !tt.HasText(slug) {
			t.Errorf("width %v: missing full slug: %v", width, tt.Texts())
		}
	}
}
