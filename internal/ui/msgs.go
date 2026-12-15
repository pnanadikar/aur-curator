package ui

// ErrorMsg wraps a synchronous (inline) failure for modal display.
type ErrorMsg struct{ Err error }

// clearToastMsg is privately emitted by setToast's own dismiss timer.
// It is intercepted by App.Update to clear a.toast when the timer's
// ID still matches — preventing the stale-dismiss race where an old
// timer wipes a new toast that was set while the previous one was
// visible.
type clearToastMsg struct {
	id int
}
