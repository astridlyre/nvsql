package ui

import (
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/theme"
)

func TestFilterPrompt(t *testing.T) {
	state := pastState()
	state.Width = 110
	line := func(state app.State, from int) string {
		lines := strings.Split(plain(Render(state)), "\n")
		return lines[(from+len(lines))%len(lines)]
	}
	for _, tt := range []struct {
		keys, want string
		cursor     int // in the text after the word
	}{
		{"f", "filter     enter to the list   esc cancel", 0},
		{"f c u", "filter cu    enter to the list   esc cancel", 2},
		{"f c u left", "filter cu    enter to the list   esc cancel", 1},
		{"f z z", "filter zz    nothing fits", 2},
	} {
		got := pressed(state, strings.Fields(tt.keys)...)
		bottom := line(got, -1)
		if !strings.Contains(bottom, tt.want) {
			t.Errorf("%q: %q, want %q", tt.keys, bottom, tt.want)
			continue
		}
		at, _, visible := Cursor(got)
		if start := len([]rune(bottom[:strings.Index(bottom, "filter")])); !visible || at.Y != state.Height-1 || at.X != start+len("filter ")+tt.cursor {
			t.Errorf("%q: cursor at %+v, %v, the word is at %d", tt.keys, at, visible, start)
		}
	}
	// Once accepted it must be clear that this isn't all, and how to get it.
	accepted := pressed(state, "f", "c", "u", "s", "t", "enter")
	screen := plain(Render(accepted))
	for _, want := range []string{`history  2 of 5 with "cust"`, "row 1 of 2", "esc back", "f filter"} {
		if !strings.Contains(screen, want) {
			t.Errorf("no %q in\n%s", want, screen)
		}
	}
	if none := plain(Render(pressed(state, "f", "z", "z", "enter"))); !strings.Contains(none, "Nothing fits") || !strings.Contains(none, "f filter") || strings.Contains(none, "put in query") {
		t.Errorf("nothing fits:\n%s", none)
	}
	empty, _ := app.Update(state, app.HistoryLoaded{ID: 1})
	if text := plain(Render(empty)); strings.Contains(text, "f filter") || !strings.Contains(text, "None") {
		t.Errorf("an empty list:\n%s", text)
	}
	for width := 5; width < 60; width++ {
		state.Width = width
		long, _ := app.Update(pressed(state, "f"), app.Pasted{Text: strings.Repeat("abc", 30) + "z"})
		if at, _, visible := Cursor(long); visible && (at.X >= width || width > 36 && !strings.Contains(line(long, -1), "z")) {
			t.Fatalf("width %d: cursor %+v, %q", width, at, line(long, -1))
		}
	}
}

func TestWhatFitsIsMarked(t *testing.T) {
	light, _ := theme.BuiltIn("light")
	hit := func(text string) string { return style(light, theme.Search).Render(text) }
	state := pastState()
	state.Theme = light
	draw := func(keys string) string {
		return drawResults(pressed(state, strings.Split(keys, ",")...), 120, 10)
	}
	filtered := draw("f,c,u,s,t,f,r")
	if got := draw("f,c,u,s,t, ,f,r"); strings.Count(got, hit("cust")) != 2 || strings.Count(got, hit("fr")) != 2 {
		t.Errorf("words: %q", got)
	}
	if strings.Contains(filtered, hit("cust")) {
		t.Error("marks what doesn't fit")
	}
	// The times aren't looked at, so they have no marks either.
	if got := draw("f,1,enter"); strings.Count(got, hit("1")) != 1 || !strings.Contains(plain(got), "12:00") {
		t.Errorf("times: %q", got)
	}
	// A search in it has the marks to itself.
	if got := draw("f,c,u,s,t,enter,/,f,r,o,m,enter"); !strings.Contains(got, hit("from")) || strings.Contains(got, hit("cust")) {
		t.Errorf("searched: %q", got)
	}
	if got := draw("f,c,u,s,t,enter,esc"); strings.Contains(got, hit("cust")) {
		t.Errorf("left: %q", got)
	}
}
