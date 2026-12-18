package widgets

import (
	"errors"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/sanitize"
)

// FitLine joins parts into one line at most width cells wide, cutting
// with "…" (messages.md P3, #581). Each part is made one line first
// (newlines become spaces). When the line is too wide the parts are cut
// in order, first to last: a part is shortened, ending in "…", or, if
// that is not enough, dropped. The last part, such as a pointer to a log
// ("(see the error log)"), is cut only when nothing else is left to cut.
// Parts are plain text; the caller styles the result. A width of 0 or
// less means the width is not known yet: the parts are joined uncut.
func FitLine(width int, parts ...string) string {
	plain := make([]string, len(parts))
	for i, p := range parts {
		plain[i] = sanitize.OneLine(p)
	}
	line := strings.Join(plain, "")
	if width <= 0 {
		return line
	}
	excess := ansi.StringWidth(line) - width
	if excess <= 0 {
		return line
	}
	dropped := false // a part before this one was dropped and stands as "…"
	for i := 0; i < len(plain)-1 && excess > 0; i++ {
		w := ansi.StringWidth(plain[i])
		if w == 0 {
			continue
		}
		if keep := w - excess; keep > 1 {
			// Shortened: its own "…" marks where it ends.
			plain[i] = ansi.Truncate(plain[i], keep, "…")
			excess = 0
			break
		}
		// Dropped: one "…" stands for it and for the parts dropped
		// just before it.
		if dropped {
			plain[i] = ""
			excess -= w
		} else {
			plain[i] = "…"
			excess -= w - 1
		}
		dropped = true
	}
	line = strings.Join(plain, "")
	if excess > 0 {
		line = ansi.Truncate(line, width, "…")
	}
	return line
}

// FitAfter is head followed by FitLine of parts, at most width cells: the
// parts are cut first, head only when the parts are gone. A lane's
// "[yay] build failed: " and a banner's "⚠ build failed: " are heads
// (messages.md P3, P4, #581).
func FitAfter(width int, head string, parts ...string) string {
	if width <= 0 {
		return FitLine(0, append([]string{head}, parts...)...)
	}
	rest := width - ansi.StringWidth(sanitize.OneLine(head))
	if rest < 2 { // no room for even "x…" after head
		return FitLine(width, sanitize.OneLine(head)+strings.Join(parts, ""))
	}
	return sanitize.OneLine(head) + FitLine(rest, parts...)
}

// reasoner is an error with its own short text for one row, in parts as
// FitLine takes them, such as build.MakepkgError's.
type reasoner interface {
	Reason() []string
}

// FailureReason is what a lane or a banner shows for err, in parts for
// FitLine: the reason of the first error in err's chain that has one
// (makepkg's, domain.md § Build), else err's whole text. The error log
// always gets err's whole text (#581).
func FailureReason(err error) []string {
	var r reasoner
	if errors.As(err, &r) {
		return r.Reason()
	}
	return []string{err.Error()}
}
