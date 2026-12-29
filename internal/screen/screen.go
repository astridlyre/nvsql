// Package screen turns Neovim's redraw events into a grid of cells. It is
// pure: Apply returns a new Screen and never changes the old one.
package screen

import (
	"maps"
	"slices"
)

// Screen is what Neovim wants drawn.
type Screen struct {
	Width, Height int
	Rows          [][]Cell
	Cursor        Position
	Busy          bool // Neovim asks for the cursor to be hidden

	Default Style         // colours for anything a style leaves unset
	Styles  map[int]Style // by highlight id; 0 is the default style
	// PaletteStyles are the same for a terminal with a palette. They leave
	// unset colours to the terminal, and have exact ones only where there is no
	// palette colour.
	PaletteStyles map[int]Style

	Mode     string // "normal", "insert", "visual" and so on
	Carets   []Caret
	CaretNow int // index into Carets
}

// Position is a cell, counted from the top left.
type Position struct{ X, Y int }

// Cell is one character. Text is empty in the right half of a wide character.
type Cell struct {
	Text  string
	Style int
}

// Color is an exact colour or one of the terminal's palette. The zero value
// means "not set".
type Color struct {
	Set     bool
	Palette bool // use Index rather than RGB
	Index   uint8
	RGB     uint32
}

// Underline is a kind of underline. The zero value is none.
type Underline string

const (
	Straight Underline = "straight"
	Curly    Underline = "curly"
	Double   Underline = "double"
	Dotted   Underline = "dotted"
	Dashed   Underline = "dashed"
)

// Style is how a cell looks.
type Style struct {
	Foreground, Background, Special           Color // Special colours the underline
	Bold, Italic, Reverse, Strikethrough, Dim bool
	Underline                                 Underline
}

// Shape is a cursor shape, as Neovim names it.
type Shape string

const (
	Block      Shape = "block"
	Horizontal Shape = "horizontal"
	Vertical   Shape = "vertical"
)

// Caret is how the cursor looks in one mode.
type Caret struct {
	Shape Shape
	Blink bool
}

// Caret returns how the cursor looks now.
func (s Screen) Caret() Caret {
	if s.CaretNow < 0 || s.CaretNow >= len(s.Carets) {
		return Caret{Shape: Block}
	}
	return s.Carets[s.CaretNow]
}

// Apply returns the screen after changes. Rows that did not change are shared
// with the old screen.
func (s Screen) Apply(changes []Change) Screen {
	s.Rows = slices.Clone(s.Rows)
	stylesCopied := false

	for _, change := range changes {
		switch c := change.(type) {
		case Resize:
			s.Rows = resized(s.Rows, c.Width, c.Height)
			s.Width, s.Height = max(c.Width, 0), max(c.Height, 0)
		case Clear:
			s.Rows = resized(nil, s.Width, s.Height)
		case Draw:
			if c.At.Y >= 0 && c.At.Y < s.Height && c.At.X >= 0 && c.At.X < s.Width {
				row := slices.Clone(s.Rows[c.At.Y])
				copy(row[c.At.X:], c.Cells)
				s.Rows[c.At.Y] = row
			}
		case Scroll:
			s.Rows = scrolled(s.Rows, clamp(c, s.Width, s.Height))
		case MoveCursor:
			s.Cursor = c.To
		case DefineStyle:
			if !stylesCopied {
				s.Styles, s.PaletteStyles, stylesCopied = copyStyles(s.Styles), copyStyles(s.PaletteStyles), true
			}
			s.Styles[c.ID], s.PaletteStyles[c.ID] = c.Style, c.Palette
		case SetDefault:
			s.Default = c.Style
		case DefineCarets:
			s.Carets = c.Carets
		case ChangeMode:
			s.Mode, s.CaretNow = c.Name, c.Caret
		case SetBusy:
			s.Busy = c.Busy
		}
	}
	return s
}

func copyStyles(styles map[int]Style) map[int]Style {
	if styles == nil {
		return map[int]Style{}
	}
	return maps.Clone(styles)
}

// resized returns new rows of the given size with the old content, cropped or
// padded with spaces.
func resized(old [][]Cell, width, height int) [][]Cell {
	rows := make([][]Cell, max(height, 0))
	for y := range rows {
		row := make([]Cell, max(width, 0))
		for x := range row {
			row[x] = Cell{Text: " "}
		}
		if y < len(old) {
			copy(row, old[y])
		}
		rows[y] = row
	}
	return rows
}

func clamp(c Scroll, width, height int) Scroll {
	c.Top, c.Bottom = max(c.Top, 0), min(c.Bottom, height)
	c.Left, c.Right = max(c.Left, 0), min(c.Right, width)
	return c
}

// scrolled returns rows with a region moved. Rows scrolled into view keep
// their old content; Neovim redraws them right after.
func scrolled(old [][]Cell, c Scroll) [][]Cell {
	if c.Left >= c.Right {
		return old
	}
	rows := slices.Clone(old)
	for y := c.Top; y < c.Bottom; y++ {
		if from := y + c.Lines; from >= c.Top && from < c.Bottom {
			row := slices.Clone(old[y])
			copy(row[c.Left:c.Right], old[from][c.Left:c.Right])
			rows[y] = row
		}
	}
	return rows
}
