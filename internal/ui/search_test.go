package ui

import (
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/theme"
)

func TestSearchPrompt(t *testing.T) {
	state := app.State{Width: 80, Height: 20, Focus: app.Results, Run: app.Run{ID: 1, Status: app.Succeeded, Result: people, Widths: grid.Widths(people)}}
	bottom := func(state app.State) string {
		lines := strings.Split(plain(Render(state)), "\n")
		return lines[len(lines)-1]
	}
	for _, tt := range []struct {
		keys   []string
		want   string
		cursor int // in the text after the slash
	}{
		{[]string{"/"}, "/    enter go there   esc cancel", 0},
		{[]string{"/", "b", "o"}, "/bo    enter go there   esc cancel", 2},
		{[]string{"/", "b", "o", "left"}, "/bo    enter go there   esc cancel", 1},
		{[]string{"/", "z", "o"}, "/zo    not found", 2},
		{[]string{"?", "b", "o"}, "?bo    enter go there   esc cancel", 2},
	} {
		got := pressed(state, tt.keys...)
		line := bottom(got)
		if !strings.Contains(line, tt.want) {
			t.Errorf("%q: %q, want %q", tt.keys, line, tt.want)
			continue
		}
		at, _, visible := Cursor(got)
		if start := strings.Index(line, tt.keys[0]); !visible || at.Y != 19 || at.X != start+1+tt.cursor {
			t.Errorf("%q: cursor at %+v, %v, the text starts at %d", tt.keys, at, visible, start)
		}
	}
	// However little room there is, the end of a long pattern stays in sight.
	for width := 5; width < 60; width++ {
		state.Width = width
		long := pressed(state, "/")
		long, _ = app.Update(long, app.Pasted{Text: strings.Repeat("abc", 30) + "z"})
		if at, _, visible := Cursor(long); visible && (at.X >= width || width > 30 && !strings.Contains(bottom(long), "z")) {
			t.Fatalf("width %d: cursor %+v, %q", width, at, bottom(long))
		}
	}
}

func TestMatchesAreMarked(t *testing.T) {
	light, _ := theme.BuiltIn("light")
	hit := func(text string) string { return style(light, theme.Search).Render(text) }

	state := app.State{Width: 80, Height: 20, Theme: light, Focus: app.Results, Run: app.Run{ID: 1, Status: app.Succeeded, Result: people, Widths: grid.Widths(people)}}
	state = pressed(state, "/", "b", "enter")
	// The match we are on is selected; the others are marked.
	got := drawResults(state, 40, 10)
	if strings.Count(got, hit("b")) != 1 || !strings.Contains(got, style(light, theme.Selection).Render(" bob  ")) {
		t.Errorf("results: %q", got)
	}
	if plain(got) != plain(drawResults(pressed(state, "j", "k"), 40, 10)) {
		t.Error("marking moved something")
	}
	if got := drawResults(pressed(state, "j"), 40, 10); strings.Contains(got, hit("b")) {
		t.Errorf("still marked: %q", got)
	}

	row := pressed(state, "enter", "/", "o", "enter")
	if got := drawResults(row, 40, 10); !strings.Contains(got, hit("o")) {
		t.Errorf("a whole row: %q", got)
	}

	tree := treeState()
	tree.Theme, tree.Focus = light, app.Sidebar
	tree = pressed(tree, "/", "e", "enter")
	if got := colored(tree, theme.Search); !slices.Contains(got, "e") {
		t.Errorf("sidebar: %q", got)
	}
}
