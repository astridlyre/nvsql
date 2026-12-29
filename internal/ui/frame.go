package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// frame draws content in a titled border, cropped or padded to exactly width
// by height cells. A focused frame has a heavier border.
func frame(title, content string, width, height int, focused bool) string {
	if width < 2 || height < 2 { // no room for a border
		return strings.Join(fitLines("", width, height), "\n")
	}
	look := frameLooks[focused]
	border, style := look.border, look.style
	inner := width - 2

	heading := ansi.Truncate(" "+title+" ", inner, "")
	rule := strings.Repeat(border.Top, inner-lipgloss.Width(heading))
	side := style.Render(border.Left)

	rows := []string{style.Render(border.TopLeft + heading + rule + border.TopRight)}
	for _, line := range fitLines(content, inner, height-2) {
		rows = append(rows, side+line+side)
	}
	rows = append(rows, style.Render(border.BottomLeft+strings.Repeat(border.Bottom, inner)+border.BottomRight))
	return strings.Join(rows, "\n")
}

// fitLines crops or pads text to exactly height lines of width cells.
func fitLines(text string, width, height int) []string {
	lines := strings.Split(text, "\n")
	fitted := make([]string, height)
	for i := range fitted {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		fitted[i] = fit(line, width)
	}
	return fitted
}

// fit crops or pads one line to exactly width cells. It measures cells rather
// than bytes, and leaves colour codes intact.
func fit(line string, width int) string {
	cropped := ansi.Truncate(line, width, "")
	return cropped + strings.Repeat(" ", max(width-lipgloss.Width(cropped), 0))
}
