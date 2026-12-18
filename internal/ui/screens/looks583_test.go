package screens

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/pramod/aur-curator/internal/analyzer"
	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// The two looks' colours as a 256-colour terminal draws them
// (theme.ErrorStyle 203, theme.CautionStyle 214).
const (
	errorColour583   = "38;5;203"
	cautionColour583 = "38;5;214"
)

// withColours583 draws in 256 colours for the rest of the test: tests see
// no colours otherwise. Not parallel: parallel tests wait until it ends.
func withColours583(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
}

// checkLook583 fails unless s holds text, drawn in colour and not in the
// other look's colour.
func checkLook583(t *testing.T, name, s, text, colour string) {
	t.Helper()
	if !strings.Contains(ansi.Strip(s), text) {
		t.Errorf("%s: %q lacks %q", name, ansi.Strip(s), text)
	}
	other := errorColour583
	if colour == errorColour583 {
		other = cautionColour583
	}
	if !strings.Contains(s, colour) || strings.Contains(s, other) {
		t.Errorf("%s: %q, want colour %s only", name, s, colour)
	}
}

// TestLooks583: a failure is ⚠ in the error style, something worth a
// look ⚠ in the caution style (messages.md P5, #583). Before, failed
// checks and local commits were both yellow 220, an update not built yet
// red without ⚠, and several failures had no ⚠.
func TestLooks583(t *testing.T) {
	withColours583(t)
	boom := errors.New("boom")

	m := newTestDetailModel()
	m.width = 100
	m.hasSnap = true
	m.snap = pkgstate.Snapshot{Pkg: "test-pkg", CommitsBehindErr: boom, LocalCommits: 2}
	rows := m.renderWarnings()
	if len(rows) != 2 {
		t.Fatalf("warning rows = %q, want 2", rows)
	}
	checkLook583(t, "failed check", rows[0], "⚠ Could not check commits behind: boom", errorColour583)
	checkLook583(t, "local commits", rows[1], "⚠ 2 local commit(s) not on upstream", cautionColour583)

	checkLook583(t, "update note", renderBuildHeader("a1b2c3d", "An update merged since (2e00dba) is not built yet."),
		"⚠ An update merged since (2e00dba) is not built yet.", cautionColour583)
	checkLook583(t, "build log", renderBuildLogView("", "", boom, ""), "⚠ Could not load the build log: boom", errorColour583)
	checkLook583(t, "artifacts", renderArtifactsView(false, nil, boom, "", nil), "⚠ Could not load artifacts: boom", errorColour583)

	m.snap = pkgstate.Snapshot{Pkg: "test-pkg", ReviewErr: boom}
	checkLook583(t, "summary", m.renderSummaryTab(), "⚠ Could not read the review", errorColour583)

	checkLook583(t, "AUR lines", renderAURLines(&domain.Review{AURError: "timeout"}),
		"⚠ AUR record not read: timeout. Maintainer not compared.", errorColour583)

	m.err = boom
	checkLook583(t, "detail screen", m.View(), "⚠ boom", errorColour583)

	review, _ := newTestReviewScreen(t)
	review.width, review.height = 100, 30
	review.err = boom
	checkLook583(t, "review screen", review.View(), "⚠ boom", errorColour583)

	rs := NewRepositoryStatusModel(deps.Dependencies{})
	rs.width = 80
	updated, _ := rs.Update(RepoStatusLoadedMsg{Err: boom})
	view := updated.View()
	checkLook583(t, "repository status", view, "⚠ boom", errorColour583)
	if strings.Contains(ansi.Strip(view), "Error: ") {
		t.Errorf("repository status = %q, want no \"Error: \"", ansi.Strip(view))
	}
}

// TestInconsistencyLinesMarked583: in the Findings tab each category's
// first line starts with ⚠; the modal's lines stay unmarked.
func TestInconsistencyLinesMarked583(t *testing.T) {
	t.Parallel()
	got := markedInconsistencyLines([]string{"a", "b"})
	plain := inconsistencyLines([]string{"a", "b"})
	if len(got) != 4 {
		t.Fatalf("lines = %q", got)
	}
	for i, line := range got {
		want := plain[i]
		if i%2 == 0 {
			want = "⚠ " + want
		}
		if line != want {
			t.Errorf("line %d = %q, want %q", i, line, want)
		}
	}
}

// TestBannerKindCapitalised583: the App sends the kind lowercase
// ("build"); the banner reads "⚠ Build failed: …". Before it read
// "⚠ build failed:", and the tests sent "Build", so they missed it.
func TestBannerKindCapitalised583(t *testing.T) {
	t.Parallel()
	m := newTestDetailModel()
	updated, _ := m.Update(msgs.OperationFailedMsg{OpID: "test-pkg", Kind: "build", Err: errors.New("boom")})
	var banner string
	for _, p := range updated.fixedPartsAboveContent() {
		if plain := ansi.Strip(p); strings.HasPrefix(plain, "⚠ ") {
			banner = plain
			break
		}
	}
	if banner != "⚠ Build failed: boom" {
		t.Errorf("banner = %q, want %q", banner, "⚠ Build failed: boom")
	}
	for in, want := range map[string]string{"approve": "Approve", "": "", "Fetch": "Fetch"} {
		if got := capitalise(in); got != want {
			t.Errorf("capitalise(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestFindingSeverityLooks583: Review's MEDIUM findings are in the
// caution style, as on the Dashboard; before they were inline orange 208
// (#583). HIGH stays in the error style. A category with no severity
// puts its inconsistency line, marked ⚠, in the Findings tab.
func TestFindingSeverityLooks583(t *testing.T) {
	withColours583(t)
	model, _ := newTestReviewScreen(t)
	model.review = &domain.Review{
		PackageName:    "yay",
		Status:         domain.ReviewPending,
		FindingsStatus: domain.FindingsRun,
		Findings: []domain.Finding{
			{Category: string(analyzer.CategoryDependsAdded), Summary: "New dependency"},
			{Category: "shell_exec", Summary: "Unsafe shell exec"},
		},
	}
	out := model.renderFindingsContent()
	for _, tt := range []struct{ look, text string }{
		{"\x1b[1;38;5;214m", "MEDIUM"},
		{"\x1b[1;38;5;203m", "HIGH"},
	} {
		if !strings.Contains(out, tt.look+tt.text) {
			t.Errorf("%s not drawn in its look:\n%q", tt.text, out)
		}
	}
	model.review.Findings = append(model.review.Findings, domain.Finding{Category: "no_such_category_583", Summary: "x"})
	if out := model.renderFindingsContent(); !strings.Contains(ansi.Strip(out), `⚠ Internal inconsistency: finding category "no_such_category_583"`) {
		t.Errorf("Findings tab lacks the marked inconsistency line:\n%s", ansi.Strip(out))
	}
	if strings.Contains(out, "38;5;208") {
		t.Errorf("orange 208 still drawn:\n%q", out)
	}
}
