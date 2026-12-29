package ui

import (
	"strings"
	"testing"

	vt "charm.land/cvt"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/screen"
	"flat9.dev/nvsql/internal/theme"
)

// tones finds what lies under each pane: every cell is either that or has a look
// that is meant to stand out.
func checkTones(t *testing.T, name string, state app.State, want map[app.Pane]theme.Role) {
	t.Helper()
	over := []theme.Role{theme.Surface, theme.Selection, theme.Search, theme.Notice, theme.Error, theme.String, theme.Popup}
	emulator := vt.NewEmulator(state.Width, state.Height)
	_, _ = emulator.WriteString(strings.ReplaceAll(Render(state), "\n", "\r\n"))
	for _, region := range app.Layout(state) {
		tone, plain := Color(state.Theme.Look(want[region.Pane]).Background), 0
		for y := region.Y; y < region.Y+region.Height; y++ {
		cells:
			for x := region.X; x < region.X+region.Width; x++ {
				cell := emulator.CellAt(x, y)
				if cell != nil && cell.Width == 0 { // the rest of a wide character
					continue
				}
				if cell == nil || cell.Style.Bg == nil {
					t.Fatalf("%s: a hole in %s at %d, %d", name, region.Pane, x, y)
				}
				if sameColor(cell.Style.Bg, tone) {
					plain++
					continue
				}
				for _, role := range over {
					if sameColor(cell.Style.Bg, Color(state.Theme.Look(role).Background)) {
						continue cells
					}
				}
				t.Fatalf("%s: %s has %v at %d, %d, want %v", name, region.Pane, cell.Style.Bg, x, y, tone)
			}
		}
		if plain < region.Width*region.Height/3 {
			t.Errorf("%s: little of %s has its tone", name, region.Pane)
		}
	}
}

func TestTones(t *testing.T) {
	usual := map[app.Pane]theme.Role{app.Sidebar: theme.Panel, app.Results: theme.Panel, app.Query: theme.Query}
	covered := map[app.Pane]theme.Role{app.Sidebar: theme.Panel, app.Results: theme.Overlay, app.Query: theme.Query}
	reading := map[app.Pane]theme.Role{app.Sidebar: theme.Panel, app.Results: theme.Panel, app.Query: theme.Overlay}
	for _, name := range []string{"light", "dark"} {
		builtIn, _ := theme.BuiltIn(name)
		for size := range 10 {
			for _, focus := range []app.Pane{app.Sidebar, app.Query, app.Results} {
				state := treeState()
				state.Theme, state.Focus, state.Width, state.Height = builtIn, focus, 60+13*size, 14+4*size
				checkTones(t, name, state, usual)
				failed := state
				failed.Run = app.Run{Status: app.Failed, Problem: "oops"}
				checkTones(t, name+", failed", failed, usual)
				failed.Run = app.Run{}
				checkTones(t, name+", nothing yet", failed, usual)
				state.Editor.Reading = true
				checkTones(t, name+", a definition", state, reading)
				state.Editor.Reading, state.Focus = false, app.Results
				checkTones(t, name+", a whole row", pressed(state, "enter"), covered)
				state.Run.Title = "customers"
				checkTones(t, name+", a look", state, covered)
				state.Editor.Status = app.EditorStopped
				checkTones(t, name+", no Neovim", state, covered)
			}
		}
	}
}

// Backgrounds that differ separate the panes. Without them it takes lines, and
// either way everything stays in its place.
func TestLinesOnlyWithoutTones(t *testing.T) {
	light, _ := theme.BuiltIn("light")
	dark, _ := theme.BuiltIn("dark")
	terminal, _ := theme.BuiltIn("terminal")
	flat := theme.Theme{Foreground: light.Foreground, Background: light.Background, Looks: map[theme.Role]theme.Look{theme.Panel: light.Look(theme.Query), theme.Query: light.Look(theme.Query)}}
	draw := func(colours theme.Theme, passing bool) string {
		state := treeState()
		state.Theme = colours
		if passing {
			state.Run.Title = "customers"
		}
		return ansi.Strip(Render(state))
	}
	for _, passing := range []bool{false, true} {
		lined := draw(terminal, passing)
		if !strings.Contains(lined, "│") || !strings.Contains(lined, "├─ ") {
			t.Errorf("nothing separates the panes:\n%s", lined)
		}
		if !sameText(draw(flat, passing), lined) {
			t.Error("a theme whose backgrounds are all the same has no lines")
		}
		for _, colours := range []theme.Theme{light, dark} {
			toned := draw(colours, passing)
			if strings.ContainsAny(toned, "│├─") {
				t.Errorf("lines:\n%s", toned)
			}
			if want := strings.NewReplacer("│", " ", "├", " ", "─", " ").Replace(lined); !sameText(toned, want) {
				t.Errorf("something moved:\n%s\nwant\n%s", toned, want)
			}
		}
	}
}

// sameText ignores what is or isn't drawn at the ends of lines.
func sameText(a, b string) bool { return plain(a) == plain(b) }

// The page with all keys goes away with any key.
func TestTheKeyPageIsTinted(t *testing.T) {
	state := working(app.Query)
	state.Keys = true
	if got := colored(state, theme.Overlay); len(got) < state.Height-app.StatusHeight {
		t.Errorf("only %q", got)
	}
}

// Someone's own Neovim colours stay as they are.
func TestNeovimKeepsItsColours(t *testing.T) {
	state := working(app.Query)
	state.Editor.Screen.Default = screen.Style{Background: screen.Color{Set: true, RGB: 0x010203}}
	if got := Render(state); !strings.Contains(got, "48;2;1;2;3m") {
		t.Errorf("%q", got)
	}
}

// In the terminal's own colours there is nothing to lay under a pane.
func TestNoTonesInTheTerminalsColours(t *testing.T) {
	terminal, _ := theme.BuiltIn("terminal")
	if got := paint(terminal, theme.Panel, "a\x1b[1mb\x1b[mc"); got != "a\x1b[1mb\x1b[mc" {
		t.Errorf("%q", got)
	}
}
