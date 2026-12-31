package screens

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/lifecycle"
)

// #658 — while a check of the Build or Confirm flow runs, the gate holds
// the keys, shows a notice after a delay, and Esc alone abandons it
// (workflow.md § While a Check Runs).

// noTimer658 is a gateWait.after that never fires, so a gate's command is
// its check alone.
func noTimer658(time.Duration, func(time.Time) tea.Msg) tea.Cmd { return nil }

func quietGate658(d deps.Dependencies) BuildGate {
	g := NewBuildGate(d)
	g.wait.after = noTimer658
	return g
}

func quietConfirm658(d deps.Dependencies) ConfirmGate {
	g := NewConfirmGate(d)
	g.wait.after = noTimer658
	return g
}

// timers658 records the timers a gate starts; fire(i) is the message of
// the i-th.
type timers658 struct {
	delays []time.Duration
	msgs   []tea.Msg
}

func (r *timers658) after(d time.Duration, f func(time.Time) tea.Msg) tea.Cmd {
	r.delays = append(r.delays, d)
	r.msgs = append(r.msgs, f(time.Time{}))
	return nil
}

// countingGit658 counts the status checks run.
type countingGit658 struct {
	gateGit
	calls *atomic.Int32
}

func (g countingGit658) Status(ctx context.Context, pkg domain.PackageName) (*git.RepositoryStatus, error) {
	g.calls.Add(1)
	return g.gateGit.Status(ctx, pkg)
}

func cleanGit658() gateGit {
	return gateGit{mockGitProvider: &mockGitProvider{}, status: &git.RepositoryStatus{Clean: true}}
}

var (
	esc658   = tea.KeyMsg{Type: tea.KeyEsc}
	enter658 = tea.KeyMsg{Type: tea.KeyEnter}
)

// startBuild658 starts a Build run for yay whose timers are recorded.
func startBuild658(d deps.Dependencies) (BuildGate, tea.Cmd, *timers658) {
	r := &timers658{}
	g := NewBuildGate(d)
	g.wait.after = r.after
	g.SetWidth(100)
	g, cmd := g.Start("yay")
	return g, cmd, r
}

// The notice is not shown at once; the timer, 200 ms, shows it.
func TestBuildWaitNotice658(t *testing.T) {
	g, _, r := startBuild658(deps.Dependencies{Git: cleanGit658()})
	if len(r.delays) != 1 || r.delays[0] != 200*time.Millisecond {
		t.Fatalf("timers %v, want one of 200ms", r.delays)
	}
	if g.ModalOpen() || g.View() != "" {
		t.Fatalf("shown before the delay: %q", ansi.Strip(g.View()))
	}
	g, cmd, handled := g.Update(r.msgs[0])
	if !handled || cmd != nil || !g.ModalOpen() {
		t.Fatalf("handled %v, cmd %v, open %v", handled, cmd != nil, g.ModalOpen())
	}
	view := ansi.Strip(g.View())
	if !strings.Contains(view, "Checking yay before the build…") || !strings.Contains(view, "[Esc] Cancel") || strings.Contains(view, "Enter") {
		t.Fatalf("notice:\n%s", view)
	}
}

// Without the seam the timer is a real one: it fires after the delay.
func TestBuildWaitRealTimer658(t *testing.T) {
	g := NewBuildGate(deps.Dependencies{Git: cleanGit658()})
	start := time.Now()
	g, cmd := g.Start("yay")
	var fired bool
	for _, m := range flatten(cmd) {
		if _, ok := m.(gateWaitMsg); ok {
			fired = true
			g, _, _ = g.Update(m)
		}
	}
	if !fired || !g.wait.shown || time.Since(start) < 200*time.Millisecond {
		t.Fatalf("fired %v, shown %v after %v", fired, g.wait.shown, time.Since(start))
	}
}

// Two checks with no question between them are one wait; a check that
// follows an answered question is a new one.
func TestBuildWaitAcrossChecks658(t *testing.T) {
	d := deps.Dependencies{Git: cleanGit658()}

	g, _, r := startBuild658(d)
	g, _, _ = g.Update(r.msgs[0])
	g, cmd, _ := g.Update(checked(g, buildGateCheckedMsg{status: git.RepositoryStatus{Clean: true}}))
	if g.stage != buildGateRebuildChecking || cmd == nil || len(r.msgs) != 1 || !g.ModalOpen() {
		t.Fatalf("stage %v, %d timers, notice %v: want the same wait to go on", g.stage, len(r.msgs), g.ModalOpen())
	}

	g, _, r = startBuild658(d)
	g, _, _ = g.Update(r.msgs[0])
	g, _, _ = g.Update(checked(g, buildGateCheckedMsg{status: git.RepositoryStatus{Clean: true}, localCommits: 1}))
	if view := ansi.Strip(g.View()); !strings.Contains(view, "1 local commit(s)") || strings.Contains(view, "Checking") {
		t.Fatalf("the question did not replace the notice:\n%s", view)
	}
	g, _, _ = g.Update(keyRune("y"))
	if g.stage != buildGateRebuildChecking || len(r.msgs) != 2 || g.ModalOpen() {
		t.Fatalf("stage %v, %d timers, notice %v: want a new wait, not shown yet", g.stage, len(r.msgs), g.ModalOpen())
	}
	if g, _, _ = g.Update(r.msgs[0]); g.ModalOpen() {
		t.Fatal("the first wait's timer showed the second's notice")
	}
	if g, _, _ = g.Update(r.msgs[1]); !g.ModalOpen() {
		t.Fatal("the second wait's timer showed nothing")
	}
}

// A timer that comes after the check has ended shows nothing.
func TestBuildLateTimer658(t *testing.T) {
	d := deps.Dependencies{Git: cleanGit658()}

	g, _, r := startBuild658(d)
	g, _, _ = g.Update(checked(g, buildGateCheckedMsg{status: git.RepositoryStatus{Clean: true}, localCommits: 1}))
	question := g.View()
	g, _, _ = g.Update(r.msgs[0])
	if g.View() != question || g.wait.shown {
		t.Fatal("a late timer changed the question")
	}
	if g, _, _ = g.Update(esc658); g.ModalOpen() {
		t.Fatal("something is shown after the question was refused")
	}

	g, _, r = startBuild658(d)
	g, _, _ = g.Update(checked(g, buildGateCheckedMsg{status: git.RepositoryStatus{Clean: true}}))
	g, cmd, _ := g.Update(rebuilt(g, buildGateRebuildMsg{headCommit: "abc"}))
	wantBuildRequested(t, cmd, "yay")
	if g, _, _ = g.Update(r.msgs[0]); g.ModalOpen() {
		t.Fatal("a late timer showed a notice after the build was requested")
	}
}

// Every key is held in both checking stages, before and after the notice
// is shown; Esc alone abandons, and the late result does nothing.
func TestBuildWaitKeys658(t *testing.T) {
	for _, stage := range []buildGateStage{buildGateChecking, buildGateRebuildChecking} {
		for _, shown := range []bool{false, true} {
			g, _, r := startBuild658(deps.Dependencies{Git: cleanGit658()})
			if shown {
				g, _, _ = g.Update(r.msgs[0])
			}
			late := tea.Msg(checked(g, buildGateCheckedMsg{status: git.RepositoryStatus{Clean: true}, localCommits: 1}))
			if stage == buildGateRebuildChecking {
				g, _, _ = g.Update(checked(g, buildGateCheckedMsg{status: git.RepositoryStatus{Clean: true}}))
				late = rebuilt(g, buildGateRebuildMsg{headCommit: "abc"})
			}
			run := g.run
			for _, k := range []tea.KeyMsg{enter658, keyRune("b"), keyRune("y"), keyRune("n"), {Type: tea.KeyDown}} {
				var cmd tea.Cmd
				var handled bool
				g, cmd, handled = g.Update(k)
				if !handled || cmd != nil || g.run != run || g.stage != stage || g.ModalOpen() != shown {
					t.Errorf("%v, shown %v: %q: handled %v, cmd %v, stage %v, open %v", stage, shown, k, handled, cmd != nil, g.stage, g.ModalOpen())
				}
			}
			g, cmd, handled := g.Update(esc658)
			if !handled || cmd != nil || g.stage != buildGateIdle || g.ModalOpen() {
				t.Errorf("%v, shown %v: Esc: handled %v, stage %v, open %v", stage, shown, handled, g.stage, g.ModalOpen())
			}
			g, cmd, _ = g.Update(late)
			if cmd != nil || g.ModalOpen() || g.Requested() {
				t.Errorf("%v, shown %v: an abandoned run went on", stage, shown)
			}
			if _, _, handled = g.Update(keyRune("b")); handled {
				t.Errorf("%v, shown %v: keys still held after Esc", stage, shown)
			}
		}
	}
}

// On both screens, b then b and Down: one check, the cursor stays, and the
// notice is drawn over the screen.
func TestScreensHoldKeysWhileChecking658(t *testing.T) {
	press := func(cmds *[]tea.Cmd, cmd tea.Cmd) {
		if cmd != nil {
			*cmds = append(*cmds, cmd)
		}
	}
	run := func(cmds []tea.Cmd) {
		for _, c := range cmds {
			flatten(c)
		}
	}

	t.Run("Dashboard", func(t *testing.T) {
		var calls atomic.Int32
		r := &timers658{}
		m := dashboard404(t, snapInState("aaa", lifecycle.Published), snapInState("bbb", lifecycle.Published))
		m.deps.Git = countingGit658{cleanGit658(), &calls}
		m.gate = NewBuildGate(m.deps)
		m.gate.wait.after = r.after
		m.gate.SetWidth(200)
		var cmds []tea.Cmd
		for _, k := range []tea.KeyMsg{keyRune("b"), keyRune("b"), {Type: tea.KeyDown}, enter658} {
			var cmd tea.Cmd
			m, cmd = m.Update(k)
			press(&cmds, cmd)
		}
		run(cmds)
		if len(cmds) != 1 || calls.Load() != 1 || m.pkgList.Cursor() != 0 {
			t.Fatalf("%d commands, %d checks, cursor %d; want 1, 1, 0", len(cmds), calls.Load(), m.pkgList.Cursor())
		}
		m, _ = m.Update(r.msgs[0])
		if !strings.Contains(ansi.Strip(m.View()), "Checking aaa before the build…") {
			t.Fatal("no notice on the Dashboard")
		}
	})
	t.Run("Package Details", func(t *testing.T) {
		var calls atomic.Int32
		r := &timers658{}
		m := detail404(snapInState("yay", lifecycle.Published))
		m.deps.Git = countingGit658{cleanGit658(), &calls}
		m.gate = NewBuildGate(m.deps)
		m.gate.wait.after = r.after
		m, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
		var cmds []tea.Cmd
		for _, k := range []tea.KeyMsg{keyRune("b"), keyRune("b"), keyRune("f"), {Type: tea.KeyCtrlPgDown}} {
			var cmd tea.Cmd
			m, cmd = m.Update(k)
			press(&cmds, cmd)
		}
		run(cmds)
		if len(cmds) != 1 || calls.Load() != 1 || m.tab != TabSummary {
			t.Fatalf("%d commands, %d checks, tab %v; want 1, 1, Summary", len(cmds), calls.Load(), m.tab)
		}
		m, _ = m.Update(r.msgs[0])
		if !strings.Contains(ansi.Strip(m.View()), "before the build…") {
			t.Fatal("no notice on Package Details")
		}
	})
}

// Confirm waits as Build does. The Dashboard gives a message to the Build
// gate first, which must leave Confirm's timer alone.
func TestConfirmWait658(t *testing.T) {
	r := &timers658{}
	g := NewConfirmGate(confirmDeps(t, &fakeInspector{}))
	g.wait.after = r.after
	g.SetWidth(200)
	g, inspect := g.Start("yay", false)
	if len(r.delays) != 1 || g.ModalOpen() {
		t.Fatalf("%d timers, open %v; want 1, not shown", len(r.delays), g.ModalOpen())
	}

	m := DashboardModel{confirmGate: g}
	m, _ = m.Update(r.msgs[0])
	shown := m.confirmGate
	view := ansi.Strip(shown.View())
	if !shown.ModalOpen() || !strings.Contains(view, "Inspecting yay…") || !strings.Contains(view, "[Esc] Cancel") || strings.Contains(view, "Enter") {
		t.Fatalf("notice:\n%s", view)
	}

	for name, g := range map[string]ConfirmGate{"before the notice": g, "with the notice": shown} {
		open := g.ModalOpen()
		for _, k := range []tea.KeyMsg{enter658, runeKey("c"), runeKey("y"), runeKey("a")} {
			var cmd tea.Cmd
			var handled bool
			g, cmd, handled = g.Update(k)
			if !handled || cmd != nil || g.stage != confirmGateInspecting || g.ModalOpen() != open {
				t.Errorf("%s: %q acted: stage %v", name, k, g.stage)
			}
		}
		g, _, _ = g.Update(esc658)
		if g.stage != confirmGateIdle || g.ModalOpen() {
			t.Errorf("%s: Esc left stage %v, open %v", name, g.stage, g.ModalOpen())
		}
	}

	// The question replaces the notice; the timer that comes late adds
	// nothing.
	g, _, _ = g.Update(inspect())
	question := g.View()
	g, _, _ = g.Update(r.msgs[0])
	if g.View() != question || g.wait.shown || !strings.Contains(ansi.Strip(question), "Confirm yay?") {
		t.Fatal("a late timer changed the question")
	}
	shown, _, _ = shown.Update(inspect())
	if shown.wait.shown {
		t.Fatal("the notice stays behind the question")
	}
}
