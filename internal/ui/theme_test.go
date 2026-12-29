package ui

import (
	"fmt"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/screen"
	"flat9.dev/nvsql/internal/theme"
)

// Every role the panes use must reach the screen. Each gets a colour of its
// own here, to be found in the output.
func TestThemeReachesThePanes(t *testing.T) {
	looks := map[theme.Role]theme.Look{}
	codes := map[theme.Role]string{}
	for role, number := range map[theme.Role]uint32{
		theme.Accent: 101, theme.Muted: 102, theme.Header: 103, theme.Selection: 104, theme.Notice: 105, theme.Error: 106, theme.Line: 107, theme.Surface: 108,
	} {
		looks[role] = theme.Look{Foreground: theme.Color{Kind: theme.Palette, Value: number}}
		codes[role] = fmt.Sprintf("38;5;%d", number)
	}
	base := app.State{Width: 100, Height: 30, Focus: app.Results, Theme: theme.Theme{Looks: looks}, Profiles: []config.Profile{{Name: "work"}}, Connection: app.Connection{Status: app.Connected}}
	rows, failed := base, base
	rows.Run = app.Run{Status: app.Succeeded, Result: people, Widths: []int{2, 4, 4}}
	failed.Run, failed.Notice = app.Run{Status: app.Failed, Problem: "oops"}, "note"
	both := Render(rows) + Render(failed)
	for role, code := range codes {
		if !strings.Contains(both, code) {
			t.Errorf("%s is not used", role)
		}
	}
}

func TestEditorColours(t *testing.T) {
	grid := screen.Screen{Width: 1, Height: 1, Rows: [][]screen.Cell{{{Text: "x", Style: 1}}},
		Default:       screen.Style{Background: screen.Color{Set: true, RGB: 0x010203}},
		Styles:        map[int]screen.Style{1: {Foreground: screen.Color{Set: true, RGB: 0x0a0b0c}}},
		PaletteStyles: map[int]screen.Style{1: {Foreground: screen.Color{Set: true, Palette: true, Index: 5}}},
	}
	if got := drawScreen(grid, false); !strings.Contains(got, "38;2;10;11;12") || !strings.Contains(got, "48;2;1;2;3") {
		t.Errorf("exact: %q", got)
	}
	if got := drawScreen(grid, true); !strings.Contains(got, "\x1b[35m") {
		t.Errorf("palette: %q, want only the terminal's magenta", got)
	}
}
