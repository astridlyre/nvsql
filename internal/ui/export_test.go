package ui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/export"
)

// naming asks for a file name, with the cursor where the | is.
func naming(name string, change func(*app.State)) app.State {
	state := working(app.Results)
	before, after, _ := strings.Cut(name, "|")
	state.Saving = app.Saving{Open: true, Format: export.CSVFile, Name: app.Line{Text: before + after, Cursor: len(before)}, Source: app.Source{Result: people}}
	if change != nil {
		change(&state)
	}
	return state
}

func TestNamePrompt(t *testing.T) {
	keys := "   enter export   tab folders   esc cancel"
	for name, tt := range map[string]struct {
		state app.State
		want  string
	}{
		"empty":       {naming("|.csv", nil), " Export 3 rows as CSV to  .csv" + keys},
		"evil":        {naming("a\x1b[2J|.csv", nil), " Export 3 rows as CSV to  a␛[2J.csv" + keys},
		"all of many": {naming("x|.csv", func(s *app.State) { s.Saving.Source.Statement = "x" }), " Export all rows as CSV to  x.csv" + keys},
		"counted": {naming("x|.csv", func(s *app.State) {
			s.Run.ID, s.Run.Total, s.Saving.Source.Run, s.Saving.Source.Statement = 7, 48210, 7, "x"
		}), " Export 48,210 rows as CSV to  x.csv" + keys},
		"cut off":       {naming("x|.csv", func(s *app.State) { s.Saving.Source.Result.Truncated = true }), " Export only the first 3 rows as CSV to  x.csv" + keys},
		"problem":       {naming("x|.csv", func(s *app.State) { s.Saving.Problem = "permission denied" }), " Export 3 rows as CSV to  x.csv   permission denied"},
		"folders":       {naming("d|.csv", func(s *app.State) { s.Saving.Folders = []string{"docs", "d\x1b"} }), " Export 3 rows as CSV to  d.csv   docs/  d␛/"},
		"exists":        {naming("a/b/x|.csv", func(s *app.State) { s.Saving.Exists = true }), " Replace a/b/x.csv?    y replace   n another name"},
		"over a notice": {naming("|.csv", func(s *app.State) { s.Notice = "Copied." }), " Export 3 rows as CSV to  .csv" + keys},
	} {
		if got := strings.TrimRight(ansi.Strip(statusBar(tt.state)), " "); got != " ● work   "+tt.want {
			t.Errorf("%s:\n%q, want\n%q", name, got, " ● work   "+tt.want)
		}
	}
}

// The cursor has to be on the letter after it, wherever that is.
func TestCursorInThePrompt(t *testing.T) {
	long := strings.Repeat("/日本/folder", 30)
	for _, name := range []string{"|.csv", "abX|.csv", "|abc.csv", "日本|.csv", "a.csv|", long + "|.csv", "|" + long, long + "|" + long} {
		for _, change := range []func(*app.State){nil, func(s *app.State) { s.Saving.Problem = strings.Repeat("long ", 40) }, func(s *app.State) { s.Saving.Folders = strings.Split(long, "/") }} {
			for width := 1; width <= 160; width++ {
				state := naming(name, change)
				state.Width = width
				at, _, shown := Cursor(state)
				bar := ansi.Strip(statusBar(state))
				if lipgloss.Width(bar) != width || width >= 30 && !shown || shown && (at.X >= width || at.Y != state.Height-1) {
					t.Fatalf("%.20s at width %d: %v, %v, %q", name, width, at, shown, bar)
				}
				if width < 30 {
					continue
				}
				_, after, _ := strings.Cut(name, "|")
				next := ansi.Cut(bar, at.X, at.X+2)
				if after != "" && !strings.HasPrefix(after, strings.TrimRight(ansi.Truncate(next, 2, ""), " ")) {
					t.Fatalf("%.20s at width %d: cursor on %q in %q", name, width, next, bar)
				}
				before := strings.TrimSuffix(name, "|"+after)
				if end := ansi.Cut(bar, 0, at.X); before != "" && !strings.HasSuffix(end, string([]rune(before)[len([]rune(before))-1])) {
					t.Fatalf("%.20s at width %d: typed letters out of sight in %q", name, width, bar)
				}
			}
		}
	}
	if bar := ansi.Strip(statusBar(naming(long+"|.csv", nil))); !strings.Contains(bar, "folder.csv") || !strings.Contains(bar, "to  …") {
		t.Errorf("the ending is out of sight: %q", bar)
	}
	if _, _, shown := Cursor(naming("x|.csv", func(s *app.State) { s.Saving.Exists = true })); shown {
		t.Error("a cursor, but nothing to type")
	}
}
