package ui

import (
	"slices"
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// navStep533 is one navigation: a Nav Menu jump, a drill-down to a
// package's screen, or Back; want is the screen shown after it.
type navStep533 struct {
	menu msgs.Screen // a Nav Menu jump to this screen, unless back or pkg is set
	pkg  domain.PackageName
	to   msgs.Screen // with pkg: the drill-down's target
	back bool
	want msgs.Screen
}

func menu533(to msgs.Screen) navStep533   { return navStep533{menu: to, want: to} }
func back533(want msgs.Screen) navStep533 { return navStep533{back: true, want: want} }
func open533(to msgs.Screen, pkg domain.PackageName) navStep533 {
	return navStep533{pkg: pkg, to: to, want: to}
}

// Menu jumps go into the back history; a jump to a screen already in it
// goes back to it (#533).
func TestMenuJumpsInHistory533(t *testing.T) {
	const (
		dash   = msgs.ScreenDashboard
		detail = msgs.ScreenPackageDetail
		review = msgs.ScreenReview
		repo   = msgs.ScreenRepositoryStatus
		// Settings has no menu key yet, but App can show it: the second
		// menu screen these cases need.
		settings = msgs.ScreenSettings
	)
	tests := []struct {
		name        string
		steps       []navStep533
		wantHistory []msgs.Screen
		wantPkg     domain.PackageName // a.detail's package at the end, when set
	}{
		{"Esc reverses a jump", []navStep533{menu533(settings), back533(dash)}, nil, ""},
		{"jumps back and forth do not grow it", []navStep533{menu533(repo), menu533(dash), menu533(repo), menu533(dash), menu533(repo)}, []msgs.Screen{dash}, ""},
		{"back through two jumps from Package Details", []navStep533{
			open533(detail, "foo"), menu533(repo), menu533(settings),
			back533(repo), back533(detail), back533(dash),
		}, nil, "foo"},
		{"a jump to a screen on the way back goes back to it", []navStep533{
			open533(detail, "foo"), menu533(repo), menu533(settings), menu533(repo),
		}, []msgs.Screen{dash, detail}, ""},
		{"never back to another package", []navStep533{
			open533(detail, "foo"), menu533(dash), open533(detail, "bar"), menu533(repo),
			back533(detail), back533(dash),
		}, nil, "bar"},
		{"a jump to the current screen changes nothing", []navStep533{menu533(repo), menu533(repo), back533(dash)}, nil, ""},
		{"Esc on the Dashboard does nothing", []navStep533{menu533(repo), menu533(dash), back533(dash)}, nil, ""},
		{"drill-down unchanged", []navStep533{open533(detail, "foo"), open533(review, "foo")}, []msgs.Screen{dash, detail}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := newApp532(t)
			for i, s := range tt.steps {
				switch {
				case s.back:
					a = update532(t, a, msgs.BackMsg{})
				case s.pkg != "":
					a = update532(t, a, msgs.NavigateMsg{To: s.to, Package: s.pkg})
				default:
					a = update532(t, a, msgs.NavigateMsg{To: s.menu, FromMenu: true})
				}
				if a.screen != s.want {
					t.Fatalf("step %d: screen %v, want %v (history %v)", i+1, a.screen, s.want, a.history)
				}
			}
			if !slices.Equal(a.history, tt.wantHistory) {
				t.Errorf("history %v, want %v", a.history, tt.wantHistory)
			}
			if tt.wantPkg != "" && a.detail.Package() != tt.wantPkg {
				t.Errorf("Package Details holds %q, want %q", a.detail.Package(), tt.wantPkg)
			}
		})
	}
}
