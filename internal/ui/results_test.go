package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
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
	counted := run(app.Succeeded, many)
	counted.Total = 48210
	tests := []struct {
		name          string
		run           app.Run
		want, summary string
	}{
		{"nothing yet", app.Run{}, " No results yet", ""},
		{"rows", run(app.Succeeded, people), " id   name   note\n  1   日本   NULL\n 20   bob    a␊b\n  3   eve", "3 rows  12 ms  on work"},
		{"scrolled", scrolled, " name   note\n bob    a␊b\n eve", "3 rows  12 ms  on work"},
		{"more than the limit", run(app.Succeeded, many), " id   name   note\n  1   日本   NULL\n 20   bob    a␊b\n  3   eve", "first 3 rows  12 ms  on work"},
		{"counted", counted, " id   name   note\n  1   日本   NULL\n 20   bob    a␊b\n  3   eve", "first 3 of 48,210 rows  12 ms  on work"},
		{"no rows", run(app.Succeeded, db.Result{Columns: people.Columns}), " id   name   note", "0 rows  12 ms  on work"},
		{"a change", run(app.Succeeded, db.Result{Affected: 1}), " 1 row affected", "12 ms  on work"},
		{"unknown effect", run(app.Succeeded, db.Result{Affected: db.Unknown}), " Done", "12 ms  on work"},
		{"just started", run(app.Running, db.Result{}), "", "on work"},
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

// What takes long shows a picture that changes, and says what goes on.
func TestLoadersAreDrawn(t *testing.T) {
	waiting := func(load app.Load, ticks int, change func(*app.State)) app.State {
		state := treeState()
		state.Waits = map[app.Load]app.Wait{load: {Ticks: ticks}}
		change(&state)
		return state
	}
	results := func(s app.State) string { return drawResults(s, 40, 5) }
	sidebar := func(s app.State) string { return drawSidebar(s, 22, 15) }
	mark := func(s app.State) string { // at the end of the first line
		title, _, _ := strings.Cut(ansi.Strip(sidebar(s)), "\n")
		return strings.TrimPrefix(title, "work  ")
	}
	for _, tt := range []struct {
		name   string
		load   app.Load
		change func(*app.State)
		draw   func(app.State) string
		after  string // follows the picture
	}{
		{"rows", app.LoadingRows, func(s *app.State) { s.Run = app.Run{Status: app.Running} }, results, " Running, ctrl+c cancels"},
		{"cancelling", app.LoadingRows, func(s *app.State) { s.Run = app.Run{Status: app.Cancelling} }, results, " Cancelling"},
		{"exporting", app.LoadingExport, func(*app.State) {}, func(s app.State) string { return resultsHeading(s, 80) }, " exporting, ctrl+c cancels"},
		{"origins", app.LoadingOrigins, func(*app.State) {}, func(s app.State) string { return resultsHeading(s, 80) }, " looking for its table, ctrl+c cancels"},
		{"indexes", app.LoadingDetail, func(s *app.State) { s.Detail = app.Detail{Open: true, Run: app.Run{Status: app.Running}} }, results, " Loading"},
		{"a plan", app.LoadingDetail, func(s *app.State) {
			s.Detail = app.Detail{Open: true, Run: app.Run{ID: 7, Status: app.Running}}
			s.Planning = app.Planning{ID: 7, Active: true}
		}, results, " Planning, ctrl+c cancels"},
		{"connecting", app.LoadingConnection, func(s *app.State) { s.Connection.Status, s.Connection.Reopening = app.Connecting, true }, mark, ""},
		{"names", app.LoadingNames, func(*app.State) {}, mark, ""},
		{"a definition", app.LoadingDefinition, func(s *app.State) { s.Asked.Node = s.Selected }, sidebar, " customers"},
	} {
		seen := map[string]bool{}
		for ticks := 5; ticks < 15; ticks++ {
			state := waiting(tt.load, ticks, tt.change)
			drawn := ansi.Strip(tt.draw(state))
			at := strings.Index(drawn, tt.after)
			if tt.after == "" {
				at = len(drawn)
			}
			picture := []rune(drawn[:max(at, 0)])
			if len(picture) == 0 || picture[len(picture)-1] < '⠀' || picture[len(picture)-1] > '⣿' {
				t.Fatalf("%s:\n%s", tt.name, ansi.Strip(tt.draw(state)))
			}
			seen[string(picture[len(picture)-1])] = true
			if all := ansi.Strip(tt.draw(state)); strings.Count(all, string(picture[len(picture)-1])) != 1 {
				t.Fatalf("%s: more than one:\n%s", tt.name, all)
			}
			for i, line := range strings.Split(ansi.Strip(Render(state)), "\n") {
				if lipgloss.Width(line) > state.Width {
					t.Fatalf("%s: line %d is %d wide", tt.name, i, lipgloss.Width(line))
				}
			}
		}
		if len(seen) < 5 {
			t.Errorf("%s: hardly moves: %v", tt.name, seen)
		}
		if got := ansi.Strip(tt.draw(waiting(tt.load, 0, tt.change))); strings.ContainsAny(got, "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏") {
			t.Errorf("%s: too early:\n%s", tt.name, got)
		}
	}
	first := waiting(app.LoadingNames, 9, func(s *app.State) { s.Schema = db.Schema{} })
	if got := ansi.Strip(sidebar(first)); !strings.Contains(got, "Loading the tables") {
		t.Errorf("nothing says why the sidebar is empty:\n%s", got)
	}
}

func TestDurations(t *testing.T) {
	for took, want := range map[time.Duration]string{
		400 * time.Microsecond: "0.4 ms", 12345 * time.Microsecond: "12 ms", 1234 * time.Millisecond: "1.23 s", 90 * time.Second: "1m30s",
	} {
		if got := grid.Duration(took); got != want {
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
	state.Detail = app.Detail{Open: true, Title: "customers  indexes", Run: app.Run{Status: app.Succeeded,
		Result: db.Result{Columns: []string{"name"}, Rows: [][]db.Value{{str("by_email")}}}, Widths: []int{8}}}
	if got := plain(drawResults(state, 60, 5)); got != " name\n by_email" {
		t.Errorf("got:\n%s", got)
	}
	if got := resultsSummary(state); got != "customers  indexes" {
		t.Errorf("summary %q", got)
	}
	if blue := colored(state, theme.Selection); !slices.Equal(blue, []string{" by_email "}) {
		t.Errorf("selected: %q", blue)
	}
	if bar := ansi.Strip(statusBar(state)); !strings.Contains(bar, "row 1 of 1   esc back") {
		t.Errorf("bar %q", bar)
	}

	state.Detail.Run = app.Run{Status: app.Succeeded, Result: db.Result{Columns: []string{"name"}}}
	if got := plain(drawResults(state, 60, 5)); got != " None" {
		t.Errorf("without indexes: %q", got)
	}
	state.Detail.Run = app.Run{Status: app.Running}
	if got := plain(drawResults(state, 60, 5)); got != "" {
		t.Errorf("while loading: %q", got)
	}
	state.Detail.Run = app.Run{Status: app.Failed, Problem: "denied"}
	if got := resultsSummary(state); got != "customers  indexes  failed" {
		t.Errorf("summary %q", got)
	}
}

// The text of a step is longer than a value may be elsewhere.
func TestStepsAreShownWhole(t *testing.T) {
	text := "    Index lookup on orders using by_customer (customer_id=customers.id)"
	result := db.Result{Columns: []string{"step"}, Rows: [][]db.Value{{{Kind: db.Text, Text: text}}}}
	run := app.Run{ID: 1, Status: app.Succeeded, Result: result, Widest: 300, Widths: grid.WidthsUpTo(result, 300)}
	state := app.State{Detail: app.Detail{Open: true, Run: run}}
	if got := ansi.Strip(drawResults(state, 100, 5)); !strings.Contains(got, text) {
		t.Errorf("got\n%s", got)
	}
}

func TestMeasuredPlan(t *testing.T) {
	result := db.Result{Columns: []string{"rows", "step"}, Rows: [][]db.Value{{{}, {Kind: db.Text, Text: "Sort"}}}}
	state := app.State{Detail: app.Detail{Open: true, Title: "plan  measured", Run: app.Run{
		ID: 1, Status: app.Succeeded, Result: result, Widths: grid.Widths(result), HideNull: true, Took: 1234 * time.Millisecond,
	}}}
	if got := ansi.Strip(drawResults(state, 40, 5)); strings.Contains(got, "NULL") || !strings.Contains(got, "Sort") {
		t.Errorf("got\n%s", got)
	}
	if got := resultsSummary(state); got != "plan  measured  1.23 s" {
		t.Errorf("summary %q", got)
	}
}

// A note stands out, everything else stays as quiet as it was.
func TestNotesStandOut(t *testing.T) {
	light, _ := theme.BuiltIn("light")
	text := func(text string) db.Value { return db.Value{Kind: db.Text, Text: text} }
	result := db.Result{Columns: []string{"note", "step"}, Rows: [][]db.Value{{{}, text("Join")}, {text("whole table"), text("Scan")}}}
	state := app.State{Theme: light, Focus: app.Query, Detail: app.Detail{Open: true, Run: app.Run{
		ID: 1, Status: app.Succeeded, Result: result, Widths: grid.Widths(result), HideNull: true, Notes: "note",
	}}}
	plain := state
	plain.Detail.Run.Notes = ""
	noted, bare := strings.Split(drawResults(state, 40, 5), "\n"), strings.Split(drawResults(plain, 40, 5), "\n")
	want := style(light, theme.Notice).Render(" whole table ")
	if !strings.Contains(noted[2], want) || strings.Contains(bare[2], want) || noted[1] != bare[1] {
		t.Errorf("got\n%q\nwithout notes\n%q", noted, bare)
	}
}

// A look into a table says so, and how to get back.
func TestLookSaysWhatItIs(t *testing.T) {
	state := app.State{Width: 100, Height: 20, Focus: app.Results, Run: app.Run{ID: 2, Title: "evil\x1b[2J", Status: app.Succeeded, Result: people, Widths: grid.Widths(people)}}
	got := plain(Render(state))
	if !strings.Contains(got, grid.Clean(state.Run.Title)+"  ") || !strings.Contains(got, "esc back") || !strings.Contains(got, "y copy") {
		t.Errorf("got\n%s", got)
	}
	state.Run.Status = app.Running // what is loading?
	if got := plain(Render(state)); !strings.Contains(got, "evil") {
		t.Errorf("while loading:\n%s", got)
	}
}

func TestOverviewOfStatements(t *testing.T) {
	ok := app.Run{ID: 1, Status: app.Succeeded, Statement: "begin", Took: time.Millisecond}
	bad := app.Run{ID: 2, Status: app.Failed, Problem: "no\x1b[2J table", Statement: "select x", Took: 2 * time.Millisecond}
	view := db.Result{Columns: []string{"#", "outcome"}, Rows: [][]db.Value{{{Kind: db.Number, Text: "1"}, {Kind: db.Text, Text: "done"}}}}
	state := app.State{Width: 100, Height: 20, Focus: app.Results, Run: bad, Batch: app.Batch{
		Shown: true, At: 1, Runs: []app.Run{ok, bad, {Statement: "commit"}}, View: app.Run{Status: app.Succeeded, Result: view, Widths: grid.Widths(view)},
	}}
	check := func(name string, want ...string) {
		t.Helper()
		got := plain(Render(state))
		for _, text := range want {
			if !strings.Contains(got, text) {
				t.Errorf("%s: no %q in\n%s", name, text, got)
			}
		}
	}
	check("stopped", "─ stopped at 2 of 3  3.0 ms ─", "1   done", "enter its result")
	state.Batch.At, state.Run = 0, ok // they looked at the first one
	check("after a look at another", "─ stopped at 2 of 3  3.0 ms ─")
	state.Batch.Shown = false
	check("inside", "─ 1 of 3  1.0 ms ─", "esc back")
	state.Batch.Runs = []app.Run{ok, ok}
	state.Batch.Shown = true
	check("all done", "─ 2 statements  2.0 ms ─")
	state.Run.Status = app.Running
	check("on its way", "─ running 1 of 2  ctrl+c cancels ─")
}
