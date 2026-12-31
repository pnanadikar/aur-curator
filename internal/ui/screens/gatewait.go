package screens

import (
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/widgets"
)

// gateWaitDelay is how long a gate's check runs before a notice says so: a
// check that ends sooner would only make it flash (workflow.md § While a
// Check Runs, #658).
const gateWaitDelay = 200 * time.Millisecond

// gateWaitSeq numbers waits process-wide, so a timer is only ever accepted
// by the wait that started it.
var gateWaitSeq uint64

// gateWaitMsg says that a wait has lasted gateWaitDelay.
type gateWaitMsg struct{ id uint64 }

// gateWait is the notice BuildGate and ConfirmGate show while a check
// runs. It is display only: whether keys are held depends on the gate's
// stage, never on the notice being shown.
type gateWait struct {
	id    uint64 // 0 when nothing is waited for
	text  string
	shown bool

	// after schedules a message after a delay: tea.Tick when nil. A test
	// seam, kept by end.
	after func(time.Duration, func(time.Time) tea.Msg) tea.Cmd
}

// begin starts a wait and its timer. A wait that already runs goes on, with
// no new timer: two checks in a row are one wait.
func (w gateWait) begin(text string) (gateWait, tea.Cmd) {
	if w.id != 0 {
		return w, nil
	}
	w.id = atomic.AddUint64(&gateWaitSeq, 1)
	w.text = text
	after := w.after
	if after == nil {
		after = tea.Tick
	}
	id := w.id
	return w, after(gateWaitDelay, func(time.Time) tea.Msg { return gateWaitMsg{id: id} })
}

// end is the wait over, or abandoned.
func (w gateWait) end() gateWait { return gateWait{after: w.after} }

// elapsed shows the notice when msg is this wait's timer; mine is false
// for any other one, which may be the other gate's.
func (w gateWait) elapsed(msg gateWaitMsg) (next gateWait, mine bool) {
	if msg.id != w.id {
		return w, false
	}
	w.shown = true
	return w, true
}

// view renders the notice, or "" while it is not shown.
func (w gateWait) view(width int) string {
	if !w.shown {
		return ""
	}
	modal := widgets.NewWaitModal(w.text)
	modal.SetWidth(width)
	return modal.View()
}

// abandonsWait reports whether key ends a wait, shown or not: Esc alone.
func abandonsWait(key tea.KeyMsg) bool {
	modal := widgets.NewWaitModal()
	result, _ := modal.Update(key)
	return result.Cancelled
}
