package ui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/screen"
)

func TestDrawScreenText(t *testing.T) {
	tests := []struct {
		name string
		row  []screen.Cell
		want string
	}{
		{name: "wide character", row: []screen.Cell{{Text: "日"}, {}, {Text: "x"}}, want: "日x"},
		// Neovim and Lip Gloss can disagree about widths. The grid has to win,
		// or everything to the right shifts.
		{name: "wider for Neovim than for us", row: []screen.Cell{{Text: "a"}, {}, {Text: "x"}}, want: "a x"},
		{name: "narrower for Neovim than for us", row: []screen.Cell{{Text: "日"}, {Text: "x"}}, want: "?x"},
		{name: "a stray wide half", row: []screen.Cell{{}, {Text: "x"}}, want: " x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ansi.Strip(drawScreen(screen.Screen{Width: len(tt.row), Height: 1, Rows: [][]screen.Cell{tt.row}}, false))
			if got != tt.want || lipgloss.Width(got) != len(tt.row) {
				t.Errorf("got %q (%d wide), want %q (%d wide)", got, lipgloss.Width(got), tt.want, len(tt.row))
			}
		})
	}
}

func TestDrawScreenStyles(t *testing.T) {
	rgb := func(c uint32) screen.Color { return screen.Color{Set: true, RGB: c} }
	s := screen.Screen{
		Width: 5, Height: 1,
		Default: screen.Style{Foreground: rgb(0x010203), Background: rgb(0x040506)},
		Styles:  map[int]screen.Style{7: {Foreground: rgb(0xff0000), Bold: true}},
		Rows:    [][]screen.Cell{{{Text: "a", Style: 7}, {Text: "b", Style: 7}, {Text: "c"}, {Text: "d", Style: 99}, {Text: "e"}}},
	}
	got := drawScreen(s, false)
	for name, want := range map[string]string{
		"neighbours with one style share one escape code": "mab\x1b",
		"the style's own colour":                          "38;2;255;0;0",
		"unset colours fall back to the default":          "48;2;4;5;6",
		"cells without a style use the default":           "38;2;1;2;3",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%s: %q not in %q", name, want, got)
		}
	}
	if red := strings.Index(got, "38;2;255;0;0"); red >= 0 && !strings.Contains(got[red:strings.Index(got, "ab")], "48;2;4;5;6") {
		t.Errorf("the styled run lost the default background: %q", got)
	}
	if got := ansi.Strip(got); got != "abcde" {
		t.Errorf("text = %q", got)
	}
}

// running is a state with Neovim's screen showing, cursor at x 2, y 1.
func running() app.State {
	state := app.State{Width: 80, Height: 24, Focus: app.Query, ResultsHidden: true}
	state.Editor.Status = app.EditorRunning
	state.Editor.Screen = screen.Screen{
		Width: 58, Height: 21, Cursor: screen.Position{X: 2, Y: 1},
		Carets: []screen.Caret{{Shape: screen.Vertical, Blink: true}},
		Rows:   [][]screen.Cell{{{Text: "@"}}, {{Text: "a"}, {Text: "b"}, {Text: "#"}}},
	}
	return state
}

// The terminal cursor must land exactly on the character Neovim means.
func TestCursorIsOnTheRightCell(t *testing.T) {
	zoomedAway := running()
	zoomedAway.SidebarHidden = true
	for _, state := range []app.State{running(), zoomedAway} {
		at, caret, ok := Cursor(state)
		if !ok {
			t.Fatal("no cursor")
		}
		line := []rune(ansi.Strip(strings.Split(Render(state), "\n")[at.Y]))
		if string(line[at.X]) != "#" {
			t.Errorf("cursor at %v is on %q, want #", at, line[at.X])
		}
		if caret != (screen.Caret{Shape: screen.Vertical, Blink: true}) {
			t.Errorf("caret = %+v", caret)
		}
	}
}

func TestCursorIsHidden(t *testing.T) {
	tests := map[string]func(*app.State){
		"another pane is focused":      func(s *app.State) { s.Focus = app.Sidebar },
		"Neovim is busy":               func(s *app.State) { s.Editor.Screen.Busy = true },
		"Neovim has stopped":           func(s *app.State) { s.Editor.Status = app.EditorStopped },
		"outside the pane, mid-resize": func(s *app.State) { s.Editor.Screen.Cursor.X = 58 },
		"no terminal size yet":         func(s *app.State) { s.Width, s.Height = 0, 0 },
	}
	for name, change := range tests {
		state := running()
		change(&state)
		if at, _, ok := Cursor(state); ok {
			t.Errorf("%s: cursor shown at %v", name, at)
		}
	}
}

func TestStoppedEditorExplainsItself(t *testing.T) {
	state := running()
	state.Editor.Status, state.Editor.Problem = app.EditorStopped, "signal: killed"
	got := ansi.Strip(Render(state))
	for _, want := range []string{"signal: killed", "enter restart", "ctrl+q quit"} {
		if !strings.Contains(got, want) {
			t.Errorf("screen lacks %q:\n%s", want, got)
		}
	}
	// It ends with what Neovim wrote, and that can be anything.
	state.Editor.Problem = "exit status 1:\n  E5113: \x1b]0;pwned\x07\x1b[2J\rlua"
	if got := Render(state); strings.Contains(got, "pwned\x07") || strings.Contains(got, "\x1b[2J") || strings.Contains(got, "\r") || !strings.Contains(ansi.Strip(got), "E5113") {
		t.Errorf("%q", got)
	}
}
