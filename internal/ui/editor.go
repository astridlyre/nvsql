package ui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/screen"
)

var underlines = map[screen.Underline]lipgloss.Underline{
	screen.Straight: lipgloss.UnderlineSingle,
	screen.Curly:    lipgloss.UnderlineCurly,
	screen.Double:   lipgloss.UnderlineDouble,
	screen.Dotted:   lipgloss.UnderlineDotted,
	screen.Dashed:   lipgloss.UnderlineDashed,
}

// drawScreen renders Neovim's grid, one line per row.
func drawScreen(s screen.Screen, palette bool) string {
	if palette { // our own copy of s
		s.Styles, s.Default = s.PaletteStyles, screen.Style{}
	}
	lines := make([]string, len(s.Rows))
	for y, row := range s.Rows {
		lines[y] = drawRow(s, row)
	}
	return strings.Join(lines, "\n")
}

// drawRow renders neighbouring cells of one style together.
func drawRow(s screen.Screen, row []screen.Cell) string {
	var line, run strings.Builder
	style := 0
	flush := func() {
		if run.Len() > 0 {
			line.WriteString(cellStyle(s, style).Render(run.String()))
			run.Reset()
		}
	}
	for x := 0; x < len(row); {
		text, width := cellText(row[x:])
		if row[x].Style != style {
			flush()
			style = row[x].Style
		}
		run.WriteString(text)
		x += width
	}
	flush()
	return line.String()
}

// cellText returns the text of the first cell and how many cells it covers. An
// empty cell to its right means Neovim drew a wide character. The text is made
// to fit even if Lip Gloss measures it differently, because one cell too many
// would shift the rest of the line.
func cellText(cells []screen.Cell) (string, int) {
	text, width := cells[0].Text, 1
	if text == "" {
		return " ", 1
	}
	if len(cells) > 1 && cells[1].Text == "" {
		width = 2
	}
	if width == 1 && len(text) == 1 && text[0] >= ' ' && text[0] <= '~' {
		return text, 1 // plain ASCII needs no measuring, and is nearly everything
	}
	if lipgloss.Width(text) > width {
		text = "?"
	}
	return fit(text, width), width
}

func cellStyle(s screen.Screen, id int) lipgloss.Style {
	look := s.Styles[id]
	style := lipgloss.NewStyle().
		Bold(look.Bold).
		Italic(look.Italic).
		Reverse(look.Reverse).
		Strikethrough(look.Strikethrough).
		Faint(look.Dim)
	if c, ok := firstSet(look.Foreground, s.Default.Foreground); ok {
		style = style.Foreground(c)
	}
	if c, ok := firstSet(look.Background, s.Default.Background); ok {
		style = style.Background(c)
	}
	if underline, ok := underlines[look.Underline]; ok {
		style = style.UnderlineStyle(underline)
		if c, ok := firstSet(look.Special, s.Default.Special); ok {
			style = style.UnderlineColor(c)
		}
	}
	return style
}

func firstSet(colors ...screen.Color) (color.Color, bool) {
	for _, c := range colors {
		switch {
		case c.Set && c.Palette:
			return paletteColor(uint32(c.Index)), true
		case c.Set:
			return exact(c.RGB), true
		}
	}
	return nil, false
}

// Cursor says where the terminal cursor belongs and how it looks. It returns
// false when the cursor should be hidden.
func Cursor(state app.State) (screen.Position, screen.Caret, bool) {
	switch {
	case app.Asking(state):
		return screen.Position{}, screen.Caret{}, false
	case state.Saving.Open:
		return promptCursor(state, namePrompt)
	case state.Search.Open:
		return promptCursor(state, searchPrompt)
	case app.Filtering(state):
		return promptCursor(state, filterPrompt)
	}
	grid := state.Editor.Screen
	if state.Focus != app.Query || state.Editor.Status != app.EditorRunning || grid.Busy || state.Keys {
		return screen.Position{}, screen.Caret{}, false
	}
	for _, region := range app.Layout(state) {
		inside := region.Inside()
		if region.Pane == app.Query && grid.Cursor.X < inside.Width && grid.Cursor.Y < inside.Height {
			at := screen.Position{X: inside.X + grid.Cursor.X, Y: inside.Y + grid.Cursor.Y}
			return at, grid.Caret(), true
		}
	}
	return screen.Position{}, screen.Caret{}, false
}

// promptCursor is the cursor in a prompt on the status line.
func promptCursor(state app.State, prompt func(app.State, int) (string, int)) (screen.Position, screen.Caret, bool) {
	label, _, room := statusFrame(state)
	_, cursor := prompt(state, room)
	at := screen.Position{X: lipgloss.Width(label) + 2 + cursor, Y: state.Height - app.StatusHeight}
	return at, screen.Caret{Shape: screen.Vertical}, cursor >= 0 && at.X < state.Width
}
