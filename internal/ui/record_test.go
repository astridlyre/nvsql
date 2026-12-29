package ui

import (
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/theme"
)

// wholeRow opens the second row of a result.
func wholeRow(width, height int) app.State {
	result := db.Result{Columns: []string{"id", "a_rather_long_name_for_a_column", "body", "gone"}, Rows: [][]db.Value{
		{number("1"), str("x"), str("y"), {}},
		{number("20"), str("日本"), str("{\"a\":[1,2],\"b\":\"some longer text that goes on\"}"), {}},
	}}
	state := app.State{Width: width, Height: height, Focus: app.Results, Zoomed: true, Run: app.Run{
		ID: 1, Status: app.Succeeded, Took: 1234567, Result: result, Widths: grid.Widths(result), Row: 1,
	}}
	state, _ = app.Update(state, app.KeyPressed{Key: "enter"})
	return state
}

func pressed(state app.State, keys ...string) app.State {
	for _, key := range keys {
		state, _ = app.Update(state, app.KeyPressed{Key: key, Text: key})
	}
	return state
}

func TestDrawRecord(t *testing.T) {
	state := wholeRow(50, 30)
	want := ` id                 20
 a_rather_long_n…   日本
 body               {
                      "a": [
                        1,
                        2
                      ],
                      "b": "some longer text
                    that goes on"
                    }
 gone               NULL`
	if got := plain(drawResults(state, 50, 27)); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	// In the middle of a long value, its name is still there.
	state = pressed(wholeRow(50, 7), "j", "j", "j", "j", "j", "j", "j")
	got := strings.Split(plain(drawResults(state, 50, 4)), "\n")
	if len(got) != 4 || !strings.HasPrefix(got[0], " body    ") || strings.Contains(strings.Join(got[1:], ""), "body") {
		t.Errorf("scrolled:\n%s", strings.Join(got, "\n"))
	}
}

// Only the focused pane shows what the keys act on: the name of the value.
func TestRecordCursor(t *testing.T) {
	light, _ := theme.BuiltIn("light")
	state := pressed(wholeRow(50, 30), "j", "j", "j")
	state.Theme = light
	selected := style(light, theme.Selection).Render(cell("body", state.Record.Names, false))
	surface := strings.SplitN(style(light, theme.Surface).Render("x"), "x", 2)[0]
	lines := strings.Split(drawResults(state, 50, 27), "\n")
	if !strings.Contains(lines[2], selected) || !strings.Contains(lines[3], surface) || strings.Contains(lines[4], surface) {
		t.Errorf("got %q", lines[2:5])
	}
	state.Focus = app.Query
	if got := drawResults(state, 50, 27); strings.Contains(got, selected) || strings.Contains(got, surface) {
		t.Errorf("without the focus: %q", got)
	}
}
