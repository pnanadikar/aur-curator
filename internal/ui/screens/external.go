package screens

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/help"
	"github.com/pramod/aur-curator/internal/logview"
	"github.com/pramod/aur-curator/internal/pager"
	"github.com/pramod/aur-curator/internal/trace"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// execProcess hands the terminal to a command (tea.ExecProcess); tests
// replace it to capture the command instead of running it.
var execProcess = tea.ExecProcess

// stderrTail is how much of a tool's stderr is kept for the toast and the
// error log.
const stderrTail = 4096

// tailBuffer keeps the last stderrTail bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - stderrTail; over > 0 {
		t.buf = append([]byte(nil), t.buf[over:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// runTool hands the terminal to cmd until it exits (tui-review.md § Your
// Own Tools, #488). Its stderr still reaches the terminal and is also
// kept: ExecProcess keeps a Stderr already set, and the redraw would wipe
// out git's message. cleanup, if set, runs when the tool has exited,
// whatever the outcome. The result is a msgs.ToolDoneMsg for App.
func runTool(what string, pkg domain.PackageName, cmd *exec.Cmd, cleanup func()) tea.Cmd {
	tail := &tailBuffer{}
	cmd.Stderr = io.MultiWriter(os.Stderr, tail)
	return execProcess(cmd, func(err error) tea.Msg {
		if cleanup != nil {
			cleanup()
		}
		return msgs.ToolDoneMsg{What: what, Pkg: pkg, Err: err, Stderr: tail.String()}
	})
}

// toolFailed is a ToolDoneMsg for a tool that never got the terminal.
func toolFailed(what string, pkg domain.PackageName, err error) tea.Cmd {
	return func() tea.Msg { return msgs.ToolDoneMsg{What: what, Pkg: pkg, Err: err} }
}

// unsafeNameChars are replaced in a temp file's name.
var unsafeNameChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// openPager writes content, as the screen shows it but without colour, to
// a private temp file and opens it in the pager; the file is removed when
// the pager exits. name ends the file's name: "<tab>.diff" on a diff tab,
// so a pager such as bat highlights it, "<tab>.txt" otherwise. Escapes
// from sanitize.ForReview (#491) are text, so they stay visible.
//
// The file is written by the returned command, not here: openPager is
// called from Update, which does no I/O (AGENTS.md § Bubble Tea Rules,
// #577). The command then returns what the pager's command returns, so
// the program hands the terminal over as before; a failed write is a
// ToolDoneMsg with the error.
func openPager(pkg domain.PackageName, name, content string) tea.Cmd {
	pattern := "aur-curator-" + unsafeNameChars.ReplaceAllString(string(pkg), "-") +
		"-*-" + unsafeNameChars.ReplaceAllString(name, "-")
	return func() tea.Msg {
		return pageCopy(pkg, pattern, ansi.Strip(content), pager.Command)
	}
}

// pageCopy writes content to a private temp file named by pattern
// (os.CreateTemp) and opens it in the pager, with the command that command
// makes for it; the file is removed when the pager exits. It does I/O, so it runs inside a command, never in Update.
// A failed write is a failed Pager ToolDoneMsg, and no pager starts.
func pageCopy(pkg domain.PackageName, pattern, content string, command func(path string) *exec.Cmd) tea.Msg {
	const what = "Pager"
	f, err := os.CreateTemp("", pattern) // mode 0600
	if err != nil {
		return toolFailed(what, pkg, err)()
	}
	path := f.Name()
	_, werr := f.WriteString(content)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(path)
		return toolFailed(what, pkg, werr)()
	}
	return runTool(what, pkg, command(path), func() { _ = os.Remove(path) })()
}

// OpenGuide opens the guide in the pager, from the Nav Menu (#661), wrapped
// for a terminal of the given width. It is aur-curator's own text, so its
// colours are kept, unlike openPager's. A failure is a failed ToolDoneMsg,
// which App toasts and logs.
//
// The returned command does the work; OpenGuide itself does no I/O.
func OpenGuide(width int) tea.Cmd {
	return func() tea.Msg {
		text, err := help.ForPager(width)
		if err != nil {
			return toolFailed("Opening the guide", "", err)()
		}
		return pageCopy("", "aur-curator-*-guide.txt", text, pager.ForGuide)
	}
}

// OpenLog opens view of the log at path in the pager, from the Nav Menu
// (#590): name is how messages call it ("error log", "activity log").
// It reads path and its rotated copies (path.1.gz to .3.gz), and
// internal/logview turns them into the view: its records, newest first,
// every value Go-quoted and hidden characters shown as escapes
// (sanitize.Escape), for the log holds text from git, makepkg and the AUR
// (#491, #611). The pager gets that text in a copy named "….log", so a
// pager such as bat can highlight it. A view with nothing in it (no log
// yet, or no record of its levels) opens no pager: a toast says so. A
// current file that cannot be read is a failed ToolDoneMsg ("Opening the
// <name>"), which App toasts and logs; a rotated copy that cannot be read
// is a line in the view.
//
// The returned command does the reading; OpenLog itself does no I/O.
func OpenLog(name string, view logview.View, path string) tea.Cmd {
	return func() tea.Msg {
		var sources []logview.Source
		data, err := os.ReadFile(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return toolFailed("Opening the "+name, "", err)()
		default:
			sources = append(sources, logview.Source{Name: filepath.Base(path), Data: data})
		}
		for n := 1; n <= rotatedCopies; n++ {
			rotated := fmt.Sprintf("%s.%d.gz", path, n)
			data, err := os.ReadFile(rotated)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			sources = append(sources, logview.Source{Name: filepath.Base(rotated), Data: data, Gzip: true, Err: err})
		}
		prefix, start := trace.Run()
		text, lines := logview.Render(view, sources, logview.Run{Prefix: prefix, Start: start})
		if lines == 0 {
			return msgs.ToastMsg{Text: "The " + name + " is empty"}
		}
		pattern := "aur-curator-*-" + unsafeNameChars.ReplaceAllString(name, "-") + ".log"
		return pageCopy("", pattern, text, pager.Command)
	}
}

// rotatedCopies is how many rotated copies of the log OpenLog reads: as
// many as applog keeps (domain.md § Workspace → Logs).
const rotatedCopies = 3

// pagerName is the temp file's name ending for a tab: its label made safe
// for a file name, with .diff when the tab shows a diff.
func pagerName(tab string, diff bool) string {
	name := strings.ToLower(strings.Trim(unsafeNameChars.ReplaceAllString(tab, "-"), "-."))
	if name == "" {
		name = "content"
	}
	if diff {
		return name + ".diff"
	}
	return name + ".txt"
}
