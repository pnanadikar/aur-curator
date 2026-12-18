package screens

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/build"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// errLong581 is wider than any test terminal, with a newline in it.
var errLong581 = errors.New(strings.Repeat("master has 1 local commit(s) not in reviewed commit 1234567; ", 4) + "\nresolve in git")

// TestDetailBannerOneRow581: Package Details' failure banner and its
// warning rows are one row each, cut with "…" to the pane's width; the
// view keeps its height (messages.md P3, #581). Before, the banner was
// cut by the terminal at its edge, and the warning rows without "…".
func TestDetailBannerOneRow581(t *testing.T) {
	t.Parallel()
	m := newTestDetailModel()
	m.width = 80
	m.opFailure = &opFailure{kind: "merge", err: errLong581}
	m.extraWarnings = []string{errLong581.Error()}
	m.syncLayout()

	parts := m.fixedPartsAboveContent()
	var banner, warning string
	for _, p := range parts {
		plain := ansi.Strip(p)
		switch {
		case strings.HasPrefix(plain, "⚠ Merge failed: "):
			banner = p
		case strings.HasPrefix(plain, "⚠ master has"):
			warning = p
		}
	}
	for name, row := range map[string]string{"banner": banner, "warning row": warning} {
		if row == "" {
			t.Fatalf("no %s in %q", name, parts)
		}
		if h := lipgloss.Height(row); h != 1 {
			t.Errorf("%s is %d rows: %q", name, h, ansi.Strip(row))
		}
		if w := ansi.StringWidth(row); w != 72 {
			t.Errorf("%s is %d wide, want 72 (the pane)", name, w)
		}
		if !strings.HasSuffix(ansi.Strip(row), "…") {
			t.Errorf("%s = %q, want it cut with …", name, ansi.Strip(row))
		}
	}
	if got := lipgloss.Height(m.View()); got != m.height {
		t.Errorf("view height = %d, want %d", got, m.height)
	}
}

// TestReviewBannerOneRow581: Review's failure banner is one row, cut with
// "…" to the pane's width (messages.md P3, #581).
func TestReviewBannerOneRow581(t *testing.T) {
	t.Parallel()
	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)
	model.width = 80
	model.opFailure = &opFailure{kind: "approve", err: errLong581}
	model.syncLayout()

	banner := model.fixedPartsAboveContent()[0]
	plain := ansi.Strip(banner)
	if !strings.HasPrefix(plain, "⚠ Approve failed: master has") {
		t.Fatalf("first row = %q, want the banner", plain)
	}
	if h := lipgloss.Height(banner); h != 1 {
		t.Errorf("banner is %d rows: %q", h, plain)
	}
	if w := ansi.StringWidth(banner); w != 72 {
		t.Errorf("banner is %d wide, want 72 (the pane)", w)
	}
	if !strings.HasSuffix(plain, "…") {
		t.Errorf("banner = %q, want it cut with …", plain)
	}
	if got := lipgloss.Height(model.View()); got != model.height {
		t.Errorf("view height = %d, want %d", got, model.height)
	}
}

// TestDetailBannerNamesOnce581: a Merge that cannot fast-forward shows
// "⚠ Merge failed: master has …" on Package Details: the banner names
// the kind, and the error under it names neither the kind nor the
// package. Before it read "⚠ merge failed: merge: merge test-pkg: …"
// (messages.md P4, #581).
func TestDetailBannerNamesOnce581(t *testing.T) {
	t.Parallel()
	m := newTestDetailModel()
	err := &git.NotFastForwardError{Package: "test-pkg", Commit: "0123456789abcdef", LocalCommits: 1}
	updated, _ := m.Update(msgs.OperationFailedMsg{OpID: "test-pkg", Kind: "merge", Err: err})
	m = updated

	var banner string
	for _, p := range m.fixedPartsAboveContent() {
		if plain := ansi.Strip(p); strings.HasPrefix(plain, "⚠ ") {
			banner = plain
			break
		}
	}
	const want = "⚠ Merge failed: master has 1 local commit(s) not in reviewed commit 0123456; fast-forward impossible"
	if !strings.HasPrefix(banner, want) {
		t.Fatalf("banner = %q, want it to start %q", banner, want)
	}
	if strings.Count(strings.ToLower(banner), "merge") != 1 || strings.Contains(banner, "test-pkg") {
		t.Errorf("banner = %q: names the kind or the package more than once", banner)
	}
}

// TestDetailBannerBuildReason581: a Build failure's banner gives makepkg's
// short reason, not the error's 200-character stderr tail (domain.md
// § Build, #581).
func TestDetailBannerBuildReason581(t *testing.T) {
	t.Parallel()
	failure := &build.MakepkgError{
		Failed: "makepkg failed",
		Err:    errors.New("exit status 4"),
		Stderr: strings.Repeat("compiler noise ", 20) + "\n==> ERROR: A failure occurred in build().\n    Aborting...\n",
	}
	got := ansi.Strip(opFailure{kind: "build", err: failure}.render(200))
	const want = "⚠ Build failed: A failure occurred in build() (see the Build Log)"
	if got != want {
		t.Errorf("banner = %q\nwant     %q", got, want)
	}
}

// TestRefusedBannerFits581: the banner after a refused decision fits the
// pane of a 120-column terminal whole, its action included; before it
// was about 190 characters and lost its end (#581).
func TestRefusedBannerFits581(t *testing.T) {
	t.Parallel()
	text := reviewChangedText("12.5-1", "2222222bbbb")
	got := ansi.Strip(opFailure{kind: "approve", err: errors.New(text)}.render(120 - 8))
	if want := "⚠ Approve failed: " + text; got != want {
		t.Errorf("banner = %q, want it whole: %q", got, want)
	}
}
