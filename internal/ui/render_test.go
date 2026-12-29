package ui

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/theme"
)

var update = flag.Bool("update", false, "rewrite golden files")

func TestRenderGolden(t *testing.T) {
	tests := []struct {
		golden string
		state  app.State
	}{
		{golden: "before_neovim", state: app.State{Width: 80, Height: 8, Focus: app.Query, ResultsHidden: true}},
		{golden: "editing", state: running()},
		{golden: "connected", state: app.State{Width: 80, Height: 12, Focus: app.Sidebar, ResultsHidden: true, Selected: 1,
			Profiles:   []config.Profile{{Name: "work"}, {Name: "staging"}, {Name: "local"}},
			Connection: app.Connection{Status: app.Connected, Profile: 0}}},
		{golden: "results", state: app.State{Width: 80, Height: 20, Focus: app.Results,
			Profiles: []config.Profile{{Name: "work"}}, Connection: app.Connection{Status: app.Connected},
			Run: app.Run{Status: app.Succeeded, Profile: "work", Took: 1234567890, Result: people, Widths: []int{2, 4, 4}, Row: 1}}},
		{golden: "all_panes", state: app.State{Width: 80, Height: 24, Focus: app.Results}},
		{golden: "sidebar_zoomed", state: app.State{Width: 60, Height: 10, Focus: app.Sidebar, Zoomed: true}},
		{golden: "neovim_stopped", state: app.State{Width: 80, Height: 8, Focus: app.Query, PendingKeys: "ctrl+w",
			Editor: app.Editor{Status: app.EditorStopped, Problem: "exit status 1: a long message that has to wrap to fit inside"}}},
	}
	for _, tt := range tests {
		t.Run(tt.golden, func(t *testing.T) {
			tt.state.ConfigPath = "~/.config/nvsql/config.toml"
			// Colours are stripped so golden files stay readable.
			got := ansi.Strip(Render(tt.state)) + "\n"
			path := filepath.Join("testdata", tt.golden+".golden")
			if *update {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// A line that is too long wraps and wrecks the whole screen. Shorter lines are
// fine: Lip Gloss trims trailing spaces.
func TestRenderFitsTheTerminal(t *testing.T) {
	for width := 1; width <= 100; width += 3 {
		for height := 1; height <= 30; height++ {
			for _, focus := range []app.Pane{app.Sidebar, app.Query, app.Results} {
				state := app.State{Width: width, Height: height, Focus: focus, PendingKeys: "ctrl+w"}
				lines := strings.Split(Render(state), "\n")
				if len(lines) != height {
					t.Fatalf("%dx%d focus %s: %d lines", width, height, focus, len(lines))
				}
				for i, line := range lines {
					if got := lipgloss.Width(line); got > width {
						t.Fatalf("%dx%d focus %s: line %d is %d wide: %q", width, height, focus, i, got, ansi.Strip(line))
					}
				}
			}
		}
	}
}

func TestRenderWaitsForTheSize(t *testing.T) {
	if got := Render(app.New()); got != "" {
		t.Errorf("Render() = %q, want nothing", got)
	}
}

func TestFrame(t *testing.T) {
	tests := []struct {
		name           string
		title, content string
		width, height  int
		focused        bool
		want           string
	}{
		{name: "pads short content", title: "a", content: "hi", width: 8, height: 4, want: "" +
			"┌ a ───┐\n" +
			"│hi    │\n" +
			"│      │\n" +
			"└──────┘"},
		{name: "focused is heavier", title: "a", content: "hi", width: 8, height: 3, focused: true, want: "" +
			"┏ a ━━━┓\n" +
			"┃hi    ┃\n" +
			"┗━━━━━━┛"},
		{name: "crops long lines and extra lines", title: "a", content: "abcdefgh\ntwo\nthree", width: 6, height: 4, want: "" +
			"┌ a ─┐\n" +
			"│abcd│\n" +
			"│two │\n" +
			"└────┘"},
		{name: "never splits a wide character", title: "a", content: "a日本語", width: 6, height: 3, want: "" +
			"┌ a ─┐\n" +
			"│a日 │\n" +
			"└────┘"},
		{name: "crops a long title", title: "results", content: "", width: 7, height: 2, want: "" +
			"┌ resu┐\n" +
			"└─────┘"},
		{name: "too small for a border", title: "a", content: "x", width: 1, height: 2, want: " \n "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ansi.Strip(frame(theme.Theme{}, tt.title, tt.content, tt.width, tt.height, tt.focused)); got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

// Half a hint is worse than none.
func TestStatusBarDropsWholeHints(t *testing.T) {
	hints := keymap.Hints(keymap.Default, keymap.Grid)
	full := " RESULTS  " + strings.Join(hints, " • ")
	for width := lipgloss.Width(" RESULTS "); width <= lipgloss.Width(full)+10; width++ {
		bar := ansi.Strip(statusBar(app.State{Width: width, Focus: app.Results}))
		shown := strings.TrimSpace(strings.TrimPrefix(bar, " RESULTS "))
		count := 0
		if shown != "" {
			count = len(strings.Split(shown, " • "))
		}
		if want := strings.Join(hints[:min(count, len(hints))], " • "); shown != want {
			t.Fatalf("width %d shows %q, want %q", width, shown, want)
		}
		if width >= lipgloss.Width(full)+1 && count != len(hints) {
			t.Errorf("width %d has room for all hints but shows %q", width, shown)
		}
	}
}
