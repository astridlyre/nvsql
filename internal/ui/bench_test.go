package ui

import (
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/screen"
)

// Every key press redraws the screen, so this has to stay well under a frame
// (16 ms) on a large terminal.
func BenchmarkRenderLargeTerminal(b *testing.B) {
	state := app.State{Width: 200, Height: 60, Focus: app.Query, ResultsHidden: true}
	state.Editor.Status = app.EditorRunning
	color := func(rgb uint32) screen.Color { return screen.Color{Set: true, RGB: rgb} }
	changes := []screen.Change{
		screen.Resize{Width: 158, Height: 57},
		screen.SetDefault{Style: screen.Style{Foreground: color(0xe0e2ea), Background: color(0x14161b)}},
		screen.DefineStyle{ID: 1, Style: screen.Style{Foreground: color(0x8cf8f7), Bold: true}},
	}
	for y := range 57 {
		var cells []screen.Cell
		for x := range 158 { // a new style every few characters, like highlighted SQL
			cells = append(cells, screen.Cell{Text: string(rune('a' + x%26)), Style: x / 6 % 2})
		}
		changes = append(changes, screen.Draw{At: screen.Position{Y: y}, Cells: cells})
	}
	state.Editor.Screen = screen.Screen{}.Apply(changes)

	for b.Loop() {
		Render(state)
	}
}

// Moving through a full page of a wide result.
func BenchmarkRenderResults(b *testing.B) {
	result := db.Result{}
	for range 40 {
		result.Columns = append(result.Columns, "column")
	}
	for range 1000 {
		row := make([]db.Value, 40)
		for i := range row {
			row[i] = str("some text")
		}
		result.Rows = append(result.Rows, row)
	}
	state := app.State{Width: 200, Height: 60, Focus: app.Results, Zoomed: true}
	state.Run = app.Run{Status: app.Succeeded, Result: result, Widths: grid.Widths(result), Row: 500, Top: 480}

	for b.Loop() {
		Render(state)
	}
}

// Going from one row with huge values to the next.
func BenchmarkWholeRow(b *testing.B) {
	body := `{"text":"` + strings.Repeat("some wörds and more ", 40_000) + `"}`
	result := db.Result{Columns: []string{"id", "body", "more"}, Rows: [][]db.Value{{number("1"), str(body), str(body)}, {number("2"), str(body), str(body)}}}
	state := app.State{Width: 200, Height: 60, Focus: app.Results, Zoomed: true}
	state.Run = app.Run{ID: 1, Status: app.Succeeded, Result: result, Widths: grid.Widths(result)}
	state = pressed(state, "enter")
	for b.Loop() {
		state = pressed(state, "l", "h")
		Render(state)
	}
}

// Moving within one.
func BenchmarkInsideARow(b *testing.B) {
	body := strings.Repeat("some words and more ", 40_000)
	result := db.Result{Columns: []string{"body"}, Rows: [][]db.Value{{str(body)}}}
	state := app.State{Width: 200, Height: 60, Focus: app.Results, Zoomed: true}
	state.Run = app.Run{ID: 1, Status: app.Succeeded, Result: result, Widths: grid.Widths(result)}
	state = pressed(state, "enter")
	for b.Loop() {
		state = pressed(state, "j")
		Render(state)
	}
}
