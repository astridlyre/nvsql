package ui

import (
	"flag"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	vt "charm.land/cvt"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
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
		{golden: "connected", state: app.State{Width: 80, Height: 12, Focus: app.Sidebar, ResultsHidden: true, Selected: app.Node{Profile: 1},
			Profiles:   []config.Profile{{Name: "work"}, {Name: "staging"}, {Name: "local"}},
			Connection: app.Connection{Status: app.Connected, Profile: 0}}},
		{golden: "results", state: app.State{Width: 80, Height: 20, Focus: app.Results,
			Profiles: []config.Profile{{Name: "work"}}, Connection: app.Connection{Status: app.Connected},
			Run: app.Run{Status: app.Succeeded, Profile: "work", Took: 1234567890, Result: people, Widths: []int{2, 4, 4}, Row: 1}}},
		{golden: "history", state: pastState()},
		{golden: "about", state: aboutState()},
		{golden: "filtered", state: pressed(pastState(), "f", "c", "u", "s", "t")},
		{golden: "saved", state: savedState("")},
		{golden: "saving", state: savedState("s")},
		{golden: "deleting", state: savedState("D")},
		{golden: "record", state: wholeRow(80, 16)},
		{golden: "working", state: working(app.Results)},
		{golden: "tree", state: treeState()},
		{golden: "keys", state: app.State{Width: 80, Height: 24, Focus: app.Query, Keys: true}},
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
				state := app.State{Width: width, Height: height, Focus: focus, PendingKeys: "ctrl+w", Profiles: []config.Profile{{Name: "work"}}, Run: working(focus).Run}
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

// working has everything on screen: a connection, a query and its rows.
func working(focus app.Pane) app.State {
	state := running()
	state.Width, state.Height, state.Focus, state.ResultsHidden = 100, 24, focus, false
	state.Profiles = []config.Profile{{Name: "work"}, {Name: "staging"}}
	state.Connection = app.Connection{Status: app.Connected}
	state.Theme, _ = theme.BuiltIn("light")
	state.Run = app.Run{Status: app.Succeeded, Profile: "work", Took: 12 * time.Millisecond, Result: people, Widths: []int{2, 4, 4}, Row: 1}
	return state
}

// colored returns the texts that are drawn on the background of a role.
func colored(state app.State, role theme.Role) []string {
	screen := vt.NewEmulator(state.Width, state.Height)
	_, _ = screen.WriteString(strings.ReplaceAll(Render(state), "\n", "\r\n"))
	want := Color(state.Theme.Look(role).Background)
	var texts []string
	for y := range state.Height {
		text := ""
		for x := range state.Width {
			cell := screen.CellAt(x, y)
			if cell != nil && cell.Style.Bg != nil && sameColor(cell.Style.Bg, want) {
				text += cell.Content
			} else if text != "" {
				texts, text = append(texts, text), ""
			}
		}
		if text != "" {
			texts = append(texts, text)
		}
	}
	return texts
}

func sameColor(a, b color.Color) bool {
	r1, g1, b1, _ := a.RGBA()
	r2, g2, b2, _ := b.RGBA()
	return r1 == r2 && g1 == g2 && b1 == b2
}

// Orange marks one thing: where a statement would run. Blue marks another: what
// the keys act on.
func TestColoursMeanOneThing(t *testing.T) {
	selected := map[app.Pane][]string{app.Query: nil, app.Results: {" bob  "}, app.Sidebar: {"● work"}}
	for focus, want := range selected {
		state := working(focus)
		state.Choice.Open = focus == app.Sidebar // there is no tree here
		if focus == app.Results {
			state.Run.Column = 1
		}
		if got := colored(state, theme.Accent); !slices.Equal(got, []string{" ● work "}) {
			t.Errorf("in %s orange is on %q", focus, got)
		}
		got := colored(state, theme.Selection)
		for i := range got {
			if focus == app.Sidebar {
				got[i] = strings.TrimSpace(got[i])
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("in %s blue is on %q, want %q", focus, got, want)
		}
	}
	for _, status := range []app.ConnectionStatus{app.Disconnected, app.FindingPassword, app.AskingPassword, app.Connecting, app.ConnectionFailed, app.Dropped} {
		state := working(app.Query)
		state.Connection.Status = status
		if got := colored(state, theme.Accent); got != nil {
			t.Errorf("%q: nothing would run, but orange is on %q", status, got)
		}
	}
}

func TestRowUnderTheCursorIsTinted(t *testing.T) {
	tinted := strings.Join(colored(working(app.Results), theme.Surface), "|")
	if !strings.Contains(tinted, " bob ") || strings.Contains(tinted, "eve") {
		t.Errorf("tinted: %q", tinted)
	}
	if tinted := strings.Join(colored(working(app.Query), theme.Surface), "|"); strings.Contains(tinted, "bob") {
		t.Errorf("tinted without focus: %q", tinted)
	}
}

func TestErrorsAreTinted(t *testing.T) {
	state := working(app.Query)
	state.Run = app.Run{Status: app.Failed, Problem: "no such column"}
	got := colored(state, theme.Error)
	if len(got) != 1 || strings.TrimSpace(got[0]) != "no such column" || len(got[0]) < 60 {
		t.Errorf("tinted: %q", got)
	}
}

func TestStatusLine(t *testing.T) {
	base := func(change func(*app.State)) app.State {
		state := working(app.Results)
		change(&state)
		return state
	}
	tests := []struct {
		name        string
		state       app.State
		left, right string
	}{
		{"results", working(app.Results), " ● work   row 2 of 3   enter whole row   y copy   e export", "ctrl+w ? keys"},
		{"no rows", base(func(s *app.State) { s.Run = app.Run{} }), " ● work", "ctrl+w ? keys"},
		{"after y", base(func(s *app.State) { s.PendingKeys = "y" }), " ● work   c value   j as JSON   v as CSV   m as Markdown   J V M all rows", "y"},
		{"after e", base(func(s *app.State) { s.PendingKeys = "e" }), " ● work   j v JSON, CSV", "e"},
		{"evil notice", base(func(s *app.State) { s.Notice = "a\x1b[2J" }), " ● work    a␛[2J", "ctrl+w ? keys"},
		{"query", working(app.Query), " ● work   enter run", "ctrl+w ? keys"},
		{"sidebar", working(app.Sidebar), " ● work   enter open, close   ctrl+l refresh names   - connections", "ctrl+w ? keys"},
		{"another connection", base(func(s *app.State) { s.Focus, s.Selected.Profile, s.Choice.Open = app.Sidebar, 1, true }), " ● work   enter connect   esc back   X disconnect", "ctrl+w ? keys"},
		{"a table", treeState(), " ● work   enter open, close   p first rows   i about   s create table", "ctrl+w ? keys"},
		{"reading", base(func(s *app.State) { s.Focus, s.Editor.Reading = app.Query, true }), " ● work   q close", "ctrl+w ? keys"},
		{"typing", base(func(s *app.State) { s.Focus, s.Editor.Screen.Mode = app.Query, "insert" }), " ● work", ""},
		{"after ctrl+w", base(func(s *app.State) { s.PendingKeys = "ctrl+w" }), " ● work   h j k l move   p back   o zoom   q hide   ? all keys", "ctrl+w"},
		{"zoomed", base(func(s *app.State) { s.Zoomed = true }), " ● work   row 2 of 3   enter whole row   y copy   e export", "zoomed   ctrl+w ? keys"},
		{"notice", base(func(s *app.State) { s.Notice = "Nothing to run" }), " ● work    Nothing to run", "ctrl+w ? keys"},
		{"cancelling", base(func(s *app.State) { s.Run.Status = app.Running }), " ● work   ctrl+c cancel", "ctrl+w ? keys"},
		{"not connected", base(func(s *app.State) { s.Connection = app.Connection{} }), " no connection   row 2 of 3   enter whole row   y copy   e export", "ctrl+w ? keys"},
		{"connecting", base(func(s *app.State) { s.Connection.Status = app.Connecting }), " … work   row 2 of 3   enter whole row   y copy   e export", "ctrl+w ? keys"},
		{"failed", base(func(s *app.State) { s.Connection.Status = app.ConnectionFailed }), " ✗ work  could not connect   row 2 of 3   enter whole row   y copy   e export", "ctrl+w ? keys"},
		{"dropped", base(func(s *app.State) { s.Connection.Status = app.Dropped }), " ✗ work  connection lost   row 2 of 3   enter whole row   y copy   e export", "ctrl+w ? keys"},
		{"a question", base(func(s *app.State) {
			s.Confirmation = app.Confirmation{Statement: "x", Summary: "delete from users where name = 'a\x1b[2J' and " + strings.Repeat("x", 200)}
		}), " ● work    Run delete from users where name = 'a␛[2J' and xxxxxxxxxxxxxxxxxx…?    y run   n cancel", ""},
		{"all keys", base(func(s *app.State) { s.Keys = true }), " ● work   any key closes this", ""},
	}
	for _, tt := range tests {
		bar := ansi.Strip(statusBar(tt.state))
		if lipgloss.Width(bar) != tt.state.Width || !strings.HasPrefix(bar, tt.left+"  ") || !strings.HasSuffix(strings.TrimRight(bar, " "), strings.TrimRight(tt.left, " ")) && tt.right == "" || !strings.HasSuffix(strings.TrimRight(bar, " "), tt.right) {
			t.Errorf("%s:\n%q, want\n%q … %q", tt.name, bar, tt.left, tt.right)
		}
	}
}

// However long the statement, the way to answer has to be in sight.
func TestQuestionFits(t *testing.T) {
	for width := 1; width < 150; width++ {
		state := working(app.Query)
		state.Width = width
		state.Confirmation = app.Confirmation{Statement: "x", Summary: strings.Repeat("日本 ", 100)}
		bar := ansi.Strip(statusBar(state))
		if lipgloss.Width(bar) != width || width >= 45 && !strings.Contains(bar, "?    y run   n cancel") {
			t.Errorf("width %d: %q", width, bar)
		}
	}
}

// Half a hint is worse than none, and the connection matters most.
func TestStatusLineOnNarrowTerminals(t *testing.T) {
	state := working(app.Results)
	state.PendingKeys = "ctrl+w"
	hints := []string{"h j k l move", "p back", "o zoom", "q hide", "? all keys"}
	for width := 1; width < 100; width++ {
		state.Width = width
		bar := ansi.Strip(statusBar(state))
		if lipgloss.Width(bar) != width {
			t.Fatalf("width %d: %q", width, bar)
		}
		rest, connected := strings.CutPrefix(bar, " ● work ")
		if width >= 8 && !connected {
			t.Fatalf("width %d lost the connection: %q", width, bar)
		}
		shown := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "ctrl+w"))
		if want := strings.Join(hints[:strings.Count(shown, "   ")+1], "   "); width >= 8 && shown != "" && shown != want {
			t.Fatalf("width %d shows %q", width, shown)
		}
	}
}

func TestAllKeysPage(t *testing.T) {
	for width := 1; width <= 140; width += 3 {
		for height := 1; height <= 50; height += 2 {
			got := strings.Split(Render(app.State{Width: width, Height: height, Focus: app.Query, Keys: true}), "\n")
			if len(got) != height {
				t.Fatalf("%dx%d: %d lines", width, height, len(got))
			}
			for _, line := range got {
				if lipgloss.Width(line) > width {
					t.Fatalf("%dx%d: too wide: %q", width, height, line)
				}
			}
		}
	}
	// A common size has to show all of them.
	text := ansi.Strip(Render(app.State{Width: 80, Height: 24, Focus: app.Query, Keys: true}))
	for _, section := range keymap.Guide(keymap.Default) {
		for _, entry := range section.Entries {
			if !strings.Contains(text, entry.Keys) || !strings.Contains(text, entry.Help) || !strings.Contains(text, section.Title) {
				t.Errorf("%s: %+v is missing:\n%s", section.Title, entry, text)
			}
		}
	}
	asking := running()
	asking.Confirmation.Statement = "x"
	if _, _, shown := Cursor(asking); shown {
		t.Error("the cursor says that Neovim gets the keys")
	}
	if _, _, shown := Cursor(app.State{Width: 80, Height: 24, Focus: app.Query, Keys: true, Editor: running().Editor}); shown {
		t.Error("the cursor shines through")
	}
}

// Lines separate, boxes only add noise.
func TestNoBoxes(t *testing.T) {
	for _, focus := range []app.Pane{app.Sidebar, app.Query, app.Results} {
		if got := ansi.Strip(Render(working(focus))); strings.ContainsAny(got, "┌┐└┘┏┓┗┛━┃") {
			t.Errorf("focus %s:\n%s", focus, got)
		}
	}
}

// A big server must not make typing slow.
func BenchmarkRenderManyTables(b *testing.B) {
	state := treeState()
	state.Width, state.Height, state.Schema.Tables = 200, 60, nil
	for i := range 20_000 {
		state.Schema.Tables = append(state.Schema.Tables, db.Table{Namespace: fmt.Sprintf("db%d", i/2000), Name: fmt.Sprintf("table_%d", i)})
	}
	state.Schema.Current = "db0"
	for b.Loop() {
		state, _ = app.Update(state, app.EditorRedrew{})
		_ = Render(state)
	}
}

// pastState shows the history of a connection.
func pastState() app.State {
	noon := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	state := app.State{Width: 80, Height: 20, Focus: app.Query, HistoryDir: "/h", Connection: app.Connection{ID: 1, Status: app.Connected}, Profiles: []config.Profile{{Name: "work", History: true}}}
	state, _ = app.Update(state, app.ListRequested{List: app.PastRuns})
	state, _ = app.Update(state, app.HistoryLoaded{ID: 1, Now: noon, Entries: []app.Entry{
		{When: noon.AddDate(0, 0, -1), Statement: "select *\nfrom customers\nwhere id = 7", Outcome: "1 row", Took: 3 * time.Millisecond, Database: "shop"},
		{When: noon.Add(-time.Hour), Statement: "begin", Outcome: "done", Batch: "a"},
		{When: noon.Add(-time.Hour), LeftOut: "may contain a password", Outcome: "failed", Batch: "a"},
		{When: noon.Add(-time.Hour), Statement: "commit", Outcome: "not run", Batch: "a"},
		{When: noon.Add(-time.Minute), Statement: "delete from customers", Outcome: "failed: Table 'x' doesn't exist"},
	}})
	return state
}

// savedState shows the saved queries, after a key.
func savedState(key string) app.State {
	noon := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	state := app.State{Width: 80, Height: 8, Focus: app.Query, SavedDir: "/s", Connection: app.Connection{ID: 1, Status: app.Connected}, Profiles: []config.Profile{{Name: "work"}}}
	state, _ = app.Update(state, app.ListRequested{List: app.SavedQueries})
	state, _ = app.Update(state, app.QueriesLoaded{ID: 1, Now: noon, Queries: []app.SavedQuery{
		{Name: "big", Problem: "too big", Changed: noon}, {Name: "top customers", Text: "select *\nfrom customers", Changed: noon.AddDate(0, 0, -1)},
	}})
	state, _ = app.Update(state, app.KeyPressed{Key: "j", Text: "j"})
	if key != "" {
		state, _ = app.Update(state, app.KeyPressed{Key: key, Text: key})
	}
	return state
}

// aboutState shows what there is to know about a table.
func aboutState() app.State {
	table := func(name string) db.Object { return db.Object{Namespace: "shop", Kind: db.BaseTable, Name: name} }
	state := app.State{Width: 110, Height: 16, Focus: app.Sidebar, ResultsHidden: true, Connection: app.Connection{ID: 1, Status: app.Connected}, Profiles: []config.Profile{{Name: "work"}},
		Schema: db.Schema{Current: "shop", Tables: []db.Table{{Namespace: "shop", Name: "orders"}}}, Selected: app.Node{Namespace: "shop", Group: "Tables", Name: "orders"}}
	state, _ = app.Update(state, app.KeyPressed{Key: "i", Text: "i"})
	state, _ = app.Update(state, app.Inspected{ID: 1, About: db.About{
		Indexes:    []db.Index{{Name: "PRIMARY", Columns: []string{"id"}, Details: []string{"unique", "btree"}}, {Name: "by_customer", Columns: []string{"customer_id", "at desc"}, Details: []string{"btree", "invisible"}}},
		RefersTo:   []db.Reference{{Name: "fk_customer", Other: table("customers"), From: []string{"customer_id"}, To: []string{"id"}, Details: []string{"on delete cascade"}}},
		ReferredBy: []db.Reference{{Name: "fk_order", Other: table("order_items"), From: []string{"shop_id", "order_id"}, To: []string{"shop_id", "id"}}},
		Triggers:   []db.TableTrigger{{Object: db.Object{Namespace: "shop", Kind: db.Trigger, Name: "keep_log"}, When: "after insert"}},
	}})
	return state
}
