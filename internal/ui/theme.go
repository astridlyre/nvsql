package ui

import (
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/theme"
)

// style turns the look of a role into something Lip Gloss can draw.
func style(t theme.Theme, role theme.Role) lipgloss.Style { return lookStyle(t.Look(role)) }

// over is the style of a role on top of another one, whose colours show where
// the first has none.
func over(t theme.Theme, role, below theme.Role) lipgloss.Style {
	look, base := t.Look(role), t.Look(below)
	if look.Foreground.Kind == theme.Unset {
		look.Foreground = base.Foreground
	}
	if look.Background.Kind == theme.Unset {
		look.Background = base.Background
	}
	return lookStyle(look)
}

// paint lays a role under text that has styles of its own. Whatever they leave
// open looks like that role.
func paint(t theme.Theme, role theme.Role, text string) string {
	const mark = "x"
	begin, end, _ := strings.Cut(style(t, role).Render(mark), mark)
	// After each piece with a style of its own the terminal is back to its defaults.
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = begin + strings.ReplaceAll(line, ansi.ResetStyle, ansi.ResetStyle+begin) + end
	}
	return strings.Join(lines, "\n")
}

func lookStyle(look theme.Look) lipgloss.Style {
	s := lipgloss.NewStyle().Bold(look.Bold).Italic(look.Italic).Underline(look.Underline).Reverse(look.Reverse).Faint(look.Faint)
	if c := Color(look.Foreground); c != nil {
		s = s.Foreground(c)
	}
	if c := Color(look.Background); c != nil {
		s = s.Background(c)
	}
	return s
}

// Color returns a colour for the terminal, or nil if it is unset.
func Color(c theme.Color) color.Color {
	switch c.Kind {
	case theme.Palette:
		return paletteColor(c.Value)
	case theme.RGB:
		return exact(c.Value)
	case theme.Unset:
	}
	return nil
}

func paletteColor(number uint32) color.Color { return lipgloss.Color(strconv.Itoa(int(number))) }

func exact(rgb uint32) color.Color {
	return color.RGBA{R: uint8(rgb >> 16), G: uint8(rgb >> 8), B: uint8(rgb), A: 0xff}
}
