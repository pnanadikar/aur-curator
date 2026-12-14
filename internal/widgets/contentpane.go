package widgets

import (
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
)

// ContentPane renders a scrollable block of pre-formatted text.
// It is the tab-agnostic counterpart to DiffPane — callers pass in
// a fully rendered string; ContentPane has no opinion on Git diffs
// or any other content domain. Lines longer than the pane are cut at
// its edge and scroll sideways (#564).
type ContentPane struct {
	viewport viewport.Model
	content  string // as last set; see Content
}

// NewContentPane constructs a ContentPane with a ready-to-use viewport.
func NewContentPane() ContentPane {
	vp := viewport.New(0, 0)
	vp.MouseWheelEnabled = true
	return ContentPane{viewport: vp}
}

// SetSize updates the viewport dimensions. A pane made wider keeps
// its sideways position only as far as the longest line needs.
func (c *ContentPane) SetSize(width, height int) {
	c.viewport.Width = max(width, 0)
	c.viewport.Height = max(height, 0)
	c.viewport.ScrollLeft(0) // re-clamps the sideways position
}

// SetContent replaces the viewport's rendered text content.
// content is expected to already be styled (e.g. via theme styles).
// The viewport gets each tab as four spaces, the way Lip Gloss renders
// one: it measures a tab as no width, so a line with tabs would be cut
// in the wrong place (#564). The sideways position is kept, as far as
// the new content's longest line allows.
func (c *ContentPane) SetContent(content string) {
	c.content = content
	c.viewport.SetContent(strings.ReplaceAll(content, "\t", tabSpaces))
	c.viewport.ScrollLeft(0) // re-clamps the sideways position
}

// Content returns the whole content as last set, styled, not just the
// part in view (the pager key, #488).
func (c ContentPane) Content() string {
	return c.content
}

// Update processes scroll keys for the viewport.
func (c *ContentPane) Update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	c.viewport, cmd = c.viewport.Update(msg)
	return cmd
}

// GotoTop scrolls to the first line and the left edge (Home, #344,
// #564).
func (c *ContentPane) GotoTop() {
	c.viewport.GotoTop()
	c.viewport.SetXOffset(0)
}

// GotoLeft scrolls back to the left edge (#564).
func (c *ContentPane) GotoLeft() { c.viewport.SetXOffset(0) }

// ScrollLeft scrolls left by half the pane's width (Left, h: #564).
func (c *ContentPane) ScrollLeft() { c.viewport.ScrollLeft(sideStep(c.viewport.Width)) }

// ScrollRight scrolls right by half the pane's width, no further than
// the longest line needs (Right, l: #564).
func (c *ContentPane) ScrollRight() { c.viewport.ScrollRight(sideStep(c.viewport.Width)) }

// LineUp scrolls up one line (Up, k: #471).
func (c *ContentPane) LineUp() { c.viewport.ScrollUp(1) }

// LineDown scrolls down one line (Down, j: #471).
func (c *ContentPane) LineDown() { c.viewport.ScrollDown(1) }

// GotoBottom scrolls to the last line (End, #344).
func (c *ContentPane) GotoBottom() { c.viewport.GotoBottom() }

// View returns the rendered viewport content.
func (c ContentPane) View() string {
	return c.viewport.View()
}

// ViewportHeight returns the current viewport height.
func (c ContentPane) ViewportHeight() int {
	return c.viewport.Height
}

// ScrollPosition returns the current scroll line.
func (c ContentPane) ScrollPosition() int {
	return c.viewport.YOffset
}

// tabSpaces is a tab as Lip Gloss renders one (its default tab width).
const tabSpaces = "    "

// sideStep is how far a pane of width scrolls sideways per key press:
// half its width, at least one column (#564). The viewport's own
// horizontal step stays 0, so its h/l and wheel handling stay inert and
// only the screens' keys move a pane sideways.
func sideStep(width int) int {
	return max(width/2, 1)
}
