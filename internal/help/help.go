// Package help holds aur-curator's guide, help.md, and renders it for the
// pager (`--help=full` on a terminal, Nav Menu 4) and as plain text
// (`--help=full` piped or redirected).
package help

import (
	_ "embed"
	"os"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/styles"
)

//go:embed help.md
var markdown string

// Markdown returns the raw embedded guide, unrendered.
func Markdown() string {
	return markdown
}

// plainWidth is the width of the plain guide; maxPagerWidth the most the
// guide is wrapped at in the pager, and minPagerWidth the least, below which
// its tables cannot be read.
const (
	plainWidth    = 80
	maxPagerWidth = 100
	minPagerWidth = 40
)

// Plain returns the guide without colour, wrapped at 80 columns.
func Plain() (string, error) { return render(plainWidth, false) }

// ForPager returns the guide for the pager on a terminal of the given width:
// wrapped to fit it, so that no table row is cut, at most 100 columns
// (plainWidth when the width is not known). It has colours unless the user
// asked for none: NO_COLOR is set and not empty (no-color.org), or TERM is
// "dumb" (#661).
func ForPager(terminalWidth int) (string, error) {
	width := plainWidth
	if terminalWidth > 0 {
		width = max(min(terminalWidth, maxPagerWidth), minPagerWidth)
	}
	colour := os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	return render(width, colour)
}

// render renders the guide with glamour, wrapped at width. The colours are
// glamour's dark style, but ordinary text has the terminal's own colour: the
// style's light grey cannot be read on a light background. The style is
// fixed, so nothing asks the terminal for its background (#661).
func render(width int, colour bool) (string, error) {
	style := styles.NoTTYStyleConfig
	if colour {
		style = styles.DarkStyleConfig
		style.Document.Color = nil
	}
	r, err := glamour.NewTermRenderer(glamour.WithStyles(style), glamour.WithWordWrap(width))
	if err != nil {
		return "", err
	}
	return r.Render(markdown)
}
