package screens

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// Package Details' first line names the package and its state, without
// a "‹ Dashboard" hint: the App header's breadcrumb shows where Esc goes
// (#533). Review's line is pinned by the App golden file.
func TestDetailHeaderNoBackHint533(t *testing.T) {
	m := PackageDetailModel{pkgName: "yay"}
	got := ansi.Strip(m.renderHeader())
	if !strings.HasPrefix(got, "yay  Lifecycle: ") {
		t.Fatalf("got %q, want it to start with the package", got)
	}
}
