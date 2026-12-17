package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/aurinfo"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/ui/msgs"
	"github.com/pramod/aur-curator/internal/ui/screens"
)

// TestStatusWarningAUR582: the last AUR check's failures join the status
// bar's warning, last, the whole check before any package
// (tui-dashboard-wireframe.md § 7).
func TestStatusWarningAUR582(t *testing.T) {
	pkgs := func(p ...domain.PackageName) []domain.PackageName { return p }
	tests := []struct {
		name            string
		skipped, failed []domain.PackageName
		aurWhole        bool
		aurFailed       []domain.PackageName
		want            string
	}{
		{"whole check", nil, nil, true, nil, "AUR check failed (see the error log)"},
		{"packages", nil, nil, false, pkgs("yay", "paru"), "AUR check failed: yay, paru (see the error log)"},
		{"packages, more than three", nil, nil, false, pkgs("a", "b", "c", "d", "e"), "AUR check failed: a, b, c, +2 more (see the error log)"},
		{"whole check wins", nil, nil, true, pkgs("yay"), "AUR check failed (see the error log)"},
		{"after a failed read", nil, pkgs("units"), true, nil, "Could not read: units (see the error log); AUR check failed (see the error log)"},
		{"all three", pkgs("x"), pkgs("units"), false, pkgs("yay"),
			"1 package not loaded (see the error log): x; could not read: units (see the error log); AUR check failed: yay (see the error log)"},
	}
	for _, tt := range tests {
		if got := statusWarning(tt.skipped, tt.failed, tt.aurWhole, tt.aurFailed); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// TestStatusBarNamesAURCheckFailures582: a failed AUR check reaches the
// status bar on any screen, and leaves it with the next check that
// succeeds; so does a package whose AUR commit could not be read.
func TestStatusBarNamesAURCheckFailures582(t *testing.T) {
	a := app404(t)
	a.width = 200
	a = updateApp(t, a, screens.PackagesLoadedMsg{Packages: []domain.PackageName{"paru", "yay"}, TraceCtx: context.Background()})
	lastLine := func() string {
		lines := strings.Split(a.View(), "\n")
		return lines[len(lines)-1]
	}
	if got := lastLine(); strings.Contains(got, "AUR") {
		t.Fatalf("status bar = %q before any check", got)
	}

	a = updateApp(t, a, msgs.AURUpdateMsg{Err: errors.New("aur.archlinux.org: timeout"), TraceCtx: context.Background()})
	for _, screen := range []msgs.Screen{msgs.ScreenDashboard, msgs.ScreenHelp} {
		a.screen = screen
		if got, want := lastLine(), "⚠ AUR check failed (see the error log)"; !strings.Contains(got, want) {
			t.Errorf("screen %v: status bar = %q, want %q", screen, got, want)
		}
	}
	a.screen = msgs.ScreenDashboard

	a = updateApp(t, a, msgs.AURUpdateMsg{Pairs: []aurinfo.VersionPair{
		{Pkg: "paru", ReviewedCommit: "a", AURCommit: "a"},
		{Pkg: "yay", ReviewedCommit: "a", AURCommitErr: errors.New("git ls-remote: timed out")},
	}, TraceCtx: context.Background()})
	if got, want := lastLine(), "⚠ AUR check failed: yay (see the error log)"; !strings.Contains(got, want) {
		t.Errorf("status bar = %q, want %q", got, want)
	}

	a = updateApp(t, a, msgs.AURUpdateMsg{Pairs: []aurinfo.VersionPair{
		{Pkg: "paru", ReviewedCommit: "a", AURCommit: "a"},
		{Pkg: "yay", ReviewedCommit: "a", AURCommit: "a"},
	}, TraceCtx: context.Background()})
	if got := lastLine(); strings.Contains(got, "AUR") {
		t.Errorf("status bar = %q after a check that succeeded", got)
	}
}
