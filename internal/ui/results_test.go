package ui

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/theme"
)

var (
	number = func(s string) db.Value { return db.Value{Kind: db.Number, Text: s} }
	str    = func(s string) db.Value { return db.Value{Kind: db.Text, Text: s} }
	people = db.Result{Columns: []string{"id", "name", "note"}, Affected: db.Unknown, Rows: [][]db.Value{
		{number("1"), str("日本"), {}}, {number("20"), str("bob"), str("a\nb")}, {number("3"), str("eve"), str("")},
	}}
)

func plain(text string) string {
	lines := strings.Split(ansi.Strip(text), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func TestDrawResults(t *testing.T) {
	run := func(status app.RunStatus, result db.Result) app.Run {
		return app.Run{Status: status, Profile: "work", Took: 12 * time.Millisecond, Result: result, Widths: []int{2, 4, 4}}
	}
	scrolled := run(app.Succeeded, people)
	scrolled.Top, scrolled.Left, scrolled.Row, scrolled.Column = 1, 1, 1, 1
	failed := run(app.Failed, db.Result{})
	failed.Problem = "syntax error near \x1b[2J'selec'"
	many := people
	many.Truncated = true
	tests := []struct {
		name          string
		run           app.Run
		want, summary string
	}{
		{"nothing yet", app.Run{}, " No results yet", ""},
		{"rows", run(app.Succeeded, people), " id   name   note\n  1   日本   NULL\n 20   bob    a␊b\n  3   eve", "3 rows  12 ms  on work"},
		{"scrolled", scrolled, " name   note\n bob    a␊b\n eve", "3 rows  12 ms  on work"},
		{"more than the limit", run(app.Succeeded, many), " id   name   note\n  1   日本   NULL\n 20   bob    a␊b\n  3   eve", "first 3 rows  12 ms  on work"},
		{"no rows", run(app.Succeeded, db.Result{Columns: people.Columns}), " id   name   note", "0 rows  12 ms  on work"},
		{"a change", run(app.Succeeded, db.Result{Affected: 1}), " 1 row affected", "12 ms  on work"},
		{"unknown effect", run(app.Succeeded, db.Result{Affected: db.Unknown}), " Done", "12 ms  on work"},
		{"running", run(app.Running, db.Result{}), " Running, ctrl+c cancels", "on work"},
		{"cancelling", run(app.Cancelling, db.Result{}), " Cancelling", "on work"},
		{"cancelled", run(app.Cancelled, db.Result{}), " Cancelled", "on work"},
		{"failed", failed, " syntax error near ␛[2J'selec'", "failed  12 ms  on work"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := plain(drawResults(app.State{Run: tt.run}, 40, 5)); got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
			if got := resultsSummary(app.State{Run: tt.run}); got != tt.summary {
				t.Errorf("summary %q, want %q", got, tt.summary)
			}
		})
	}
}

func TestDurations(t *testing.T) {
	for took, want := range map[time.Duration]string{
		400 * time.Microsecond: "0.4 ms", 12345 * time.Microsecond: "12 ms", 1234 * time.Millisecond: "1.23 s", 90 * time.Second: "1m30s",
	} {
		if got := duration(took); got != want {
			t.Errorf("%v: %q, want %q", took, got, want)
		}
	}
}

// The rows may come from the connection before this one.
func TestSummaryNamesOnlyAnotherConnection(t *testing.T) {
	state := working(app.Query)
	if got := resultsSummary(state); got != "3 rows  12 ms" {
		t.Errorf("same connection: %q", got)
	}
	state.Connection.Profile = 1
	if got := resultsSummary(state); got != "3 rows  12 ms  on work" {
		t.Errorf("another one: %q", got)
	}
}

func TestHeadersSitAboveTheirNumbers(t *testing.T) {
	result := db.Result{Columns: []string{"n", "t", "nothing"}, Rows: [][]db.Value{{{}, str("text"), {}}, {number("12345"), str("x"), {}}}}
	run := app.Run{Status: app.Succeeded, Result: result, Widths: []int{5, 4, 7}}
	if got, want := strings.Split(plain(drawResults(app.State{Run: run}, 40, 5)), "\n")[0], "     n   t      nothing"; got != want {
		t.Errorf("header %q, want %q", got, want)
	}
}

// The cursor shows only where keys would move it.
func TestResultCursor(t *testing.T) {
	state := app.State{Focus: app.Results, Run: app.Run{Status: app.Succeeded, Result: people, Widths: []int{2, 4, 4}, Row: 1, Column: 1}}
	marked := style(theme.Theme{}, theme.Selection).Render(" bob  ")
	if got := drawResults(state, 40, 5); strings.Count(got, marked) != 1 {
		t.Errorf("cursor missing:\n%q", got)
	}
	state.Focus = app.Query
	if got := drawResults(state, 40, 5); strings.Contains(got, marked) {
		t.Errorf("cursor without focus:\n%q", got)
	}
}

func TestResultsNeverOverflow(t *testing.T) {
	for width := 1; width < 60; width += 3 {
		for height := range 8 {
			for column := range 3 {
				state := app.State{Focus: app.Results, Run: app.Run{Status: app.Succeeded, Result: people, Widths: []int{2, 4, 4}, Column: column, Left: column}}
				got := drawResults(state, width, height)
				if strings.Count(got, "\n") >= max(height, 1) {
					t.Fatalf("%dx%d: too high", width, height)
				}
				for line := range strings.SplitSeq(got, "\n") {
					if lipgloss.Width(line) > width {
						t.Fatalf("%dx%d: too wide: %q", width, height, line)
					}
				}
			}
		}
	}
}

func TestNoticeReplacesTheHints(t *testing.T) {
	bar := ansi.Strip(statusBar(app.State{Width: 80, Focus: app.Sidebar, Notice: "No statement here"}))
	if !strings.Contains(bar, "No statement here") || strings.Contains(bar, "enter connect") {
		t.Errorf("bar = %q", bar)
	}
}

func TestDetailTakesThePlaceOfTheResult(t *testing.T) {
	state := working(app.Results)
	state.Detail = app.Detail{Open: true, Title: "customers  create table", Run: app.Run{Status: app.Succeeded, Text: "create table customers (\n\tid int\x1b[2J\n)", Row: 1}}
	if got := plain(drawResults(state, 60, 5)); got != " create table customers (\n     id int␛[2J\n )" {
		t.Errorf("got:\n%s", got)
	}
	if got := resultsSummary(state); got != "customers  create table" {
		t.Errorf("summary %q", got)
	}
	if blue := colored(state, theme.Selection); len(blue) != 1 || !strings.Contains(blue[0], "id int") {
		t.Errorf("selected: %q", blue)
	}
	if bar := ansi.Strip(statusBar(state)); !strings.Contains(bar, "esc back to results") {
		t.Errorf("bar %q", bar)
	}

	state.Detail.Run = app.Run{Status: app.Succeeded, Result: db.Result{Columns: []string{"name"}}}
	state.Detail.Title = "customers  indexes"
	if got := plain(drawResults(state, 60, 5)); got != " None" {
		t.Errorf("without indexes: %q", got)
	}
	state.Detail.Run = app.Run{Status: app.Running}
	if got := plain(drawResults(state, 60, 5)); got != " Loading" {
		t.Errorf("while loading: %q", got)
	}
	state.Detail.Run = app.Run{Status: app.Failed, Problem: "denied"}
	if got := resultsSummary(state); got != "customers  indexes  failed" {
		t.Errorf("summary %q", got)
	}
}
