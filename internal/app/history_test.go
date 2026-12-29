package app

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/sqltext"
)

// recording is connected, and keeps a history.
func recording() State {
	state := browsing()
	state.Profiles = batching().Profiles
	state.Profiles[0].History, state.HistoryDir, state.QueryDir = true, "/h", "/q"
	state.Profiles[0].Syntax.Secret = []string{"password"}
	state.Profiles[0].Syntax.Quotes = []sqltext.Quote{{Open: '\'', Close: '\''}}
	state, _ = play(state, keys("ctrl+w l"))
	return state
}

const historyFile = "/h/local.jsonl"

func one(text string) Event { return QueryRequested{Text: text, Selected: true, For: ToRun} }

func TestWhatRanIsRemembered(t *testing.T) {
	failed := QueryFailed{ID: 1, Problem: "no", Took: time.Second}
	for name, tt := range map[string]struct {
		events []Event
		want   []Entry
	}{
		"rows":       {[]Event{one("select 1;"), gave(1, 3)}, []Entry{{Statement: "select 1", Outcome: "3 rows", Database: "shop"}}},
		"a change":   {[]Event{one("delete x"), changed(1, 2)}, []Entry{{Statement: "delete x", Outcome: "2 rows affected", Took: 2 * time.Millisecond, Database: "shop"}}},
		"a mistake":  {[]Event{one("select x"), failed}, []Entry{{Statement: "select x", Outcome: "failed: no", Took: time.Second, Database: "shop"}}},
		"cancelled":  {[]Event{one("select x"), QueryFailed{ID: 1, Cancelled: true}}, []Entry{{Statement: "select x", Outcome: "cancelled", Database: "shop"}}},
		"a password": {[]Event{one("set password = 'x'"), QueryFailed{ID: 1, Problem: "near 'x'"}}, []Entry{{LeftOut: "may contain a password", Outcome: "failed", Database: "shop"}}},
		"too long":   {[]Event{one("select " + strings.Repeat("1", longestKept)), gave(1, 1)}, []Entry{{LeftOut: "too long", Outcome: "1 row", Database: "shop"}}},
		"a look":     {append(keys("ctrl+w h j p"), gave(1, 3)), nil},
		"late":       {[]Event{one("select 1"), gave(7, 3)}, nil},
	} {
		state, effects := play(recording(), tt.events)
		var got []Entry
		for _, effect := range only[Remember](effects) {
			got = append(got, effect.Entries...)
			if effect.Path != historyFile || effect.Group != 0 {
				t.Errorf("%s: %+v", name, effect)
			}
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %+v, want %+v", name, got, tt.want)
		}
		// Off means off.
		state = recording()
		state.Profiles[0].History = false
		if _, effects := play(state, tt.events); len(only[Remember](effects)) > 0 {
			t.Errorf("%s: kept although it is off", name)
		}
	}

	// Leaving during a statement: it may have done its work.
	_, effects := play(recording(), append([]Event{one("delete x")}, keys("ctrl+w h - j enter")...))
	if got := only[Remember](effects); len(got) != 1 || got[0].Entries[0].Outcome != "cancelled" || got[0].Path != historyFile {
		t.Errorf("switching: %+v", got)
	}
	_, effects = play(recording(), []Event{several, done(1), EditorExited{}})
	got := only[Remember](effects)
	if len(got) != 2 || len(got[1].Entries) != 3 || got[1].Entries[0].Outcome != "cancelled" || len(only[Exit](effects)) != 1 {
		t.Errorf("quitting: %+v", got)
	}
}

// A block must come back whole, also what never ran.
func TestBatchesAreRemembered(t *testing.T) {
	for name, tt := range map[string]struct {
		events []Event
		want   string
	}{
		"all":      {[]Event{several, done(1), changed(2, 7), gave(3, 5), done(4)}, "done, 7 rows affected, 5 rows, done"},
		"stopped":  {[]Event{several, done(1), QueryFailed{ID: 2, Problem: "no"}}, "done, failed: no, not run, not run"},
		"switched": {append([]Event{several, done(1)}, keys("ctrl+w h - j enter")...), "done, cancelled, not run, not run"},
	} {
		_, effects := play(recording(), tt.events)
		var outcomes, statements []string
		for _, effect := range only[Remember](effects) {
			if effect.Group != 1 {
				t.Errorf("%s: group %d", name, effect.Group)
			}
			for _, entry := range effect.Entries {
				outcomes, statements = append(outcomes, entry.Outcome), append(statements, entry.Statement)
			}
		}
		if strings.Join(outcomes, ", ") != tt.want || strings.Join(statements, ";") != "begin;update a set b = 1;select 1;commit" {
			t.Errorf("%s: %q, %q", name, outcomes, statements)
		}
	}
}

func past() HistoryLoaded {
	noon := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	return HistoryLoaded{ID: 1, Now: noon, Entries: []Entry{
		{When: noon.AddDate(0, 0, -1), Statement: "select\n  1", Outcome: "1 row"},
		{When: noon.Add(-time.Hour), Statement: "begin", Outcome: "done", Batch: "a"},
		{When: noon.Add(-time.Hour), LeftOut: "may contain a password", Outcome: "done", Batch: "a"},
		{When: noon.Add(-time.Minute), Statement: "select 9", Outcome: "1 row"}, // from another nvsql
		{When: noon.Add(-time.Hour), Statement: "commit", Outcome: "done", Took: time.Second, Batch: "a", Database: "shop"},
	}}
}

func TestShowingTheHistory(t *testing.T) {
	for _, open := range []Event{ListRequested{List: PastRuns}, nil} {
		state := recording()
		events := []Event{open}
		if open == nil {
			state, _ = play(state, keys("ctrl+w h"))
			events = keys("g l")
		}
		from := state.Focus
		loading, effects := play(state, events)
		if got := only[LoadHistory](effects); len(got) != 1 || got[0] != (LoadHistory{ID: 1, Path: historyFile}) || Shown(loading).Status != Running {
			t.Fatalf("%v", effects)
		}
		state, _ = play(loading, []Event{past()})
		if state.Focus != Results || state.ResultsHidden || KeyContext(state) != keymap.History {
			t.Errorf("focus %s, keys of %s", state.Focus, KeyContext(state))
		}
		rows := Shown(state).Result.Rows
		if len(rows) != 5 || Shown(state).Row != 4 {
			t.Fatalf("%d rows, at %d", len(rows), Shown(state).Row)
		}
		var lines []string
		for _, row := range rows {
			var cells []string
			for _, value := range row {
				cells = append(cells, value.Text)
			}
			lines = append(lines, strings.Join(cells, "|"))
		}
		want := []string{
			"|2026-05-03 12:00|select 1|1 row||", "┌|11:00:00|begin|done||", "└|11:00:00|left out, may contain a password|done||",
			"|11:59:00|select 9|1 row||", "╶|11:00:00|commit|done|1.00 s|shop",
		}
		if !reflect.DeepEqual(lines, want) {
			t.Errorf("shows\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
		}
		if back, _ := play(state, keys("esc")); back.Detail.Open || back.Focus != from || !back.ResultsHidden {
			t.Errorf("esc: focus %s, hidden %v", back.Focus, back.ResultsHidden)
		}
	}

	// It covers a result, and leads back to it.
	result, _ := play(recording(), []Event{one("select 1"), gave(1, 9)})
	state, _ := play(result, []Event{ListRequested{List: PastRuns}, past()})
	if back, _ := play(state, keys("q")); !reflect.DeepEqual(Shown(back), Shown(result)) || back.Focus != Query || back.ResultsHidden {
		t.Errorf("back at %+v, focus %s", Shown(back), back.Focus)
	}
	if late, _ := play(state, append(keys("esc"), past())); late.Detail.Open {
		t.Error("a late answer opens it again")
	}
	if late, _ := play(result, []Event{ListRequested{List: PastRuns}, ListRequested{List: PastRuns}, past()}); Shown(late).Status != Running {
		t.Error("an answer to an earlier question counts")
	}
	if failed, _ := play(result, []Event{ListRequested{List: PastRuns}, HistoryLoaded{ID: 1, Problem: "no permission"}}); Shown(failed).Problem != "no permission" {
		t.Errorf("failed: %+v", Shown(failed))
	}

	off := recording()
	off.Profiles[0].History = false
	for name, state := range map[string]State{"off": off, "not connected": atQuery(local)} {
		if got, effects := play(state, []Event{ListRequested{List: PastRuns}}); got.Detail.Open || len(only[LoadHistory](effects)) > 0 || got.Notice == "" {
			t.Errorf("%s: %+v", name, got.Detail)
		}
	}
}

func TestPuttingItBack(t *testing.T) {
	state, _ := play(recording(), []Event{ListRequested{List: PastRuns}, past()})
	const block = "begin;\n-- left out, may contain a password\ncommit;\n"
	for typed, want := range map[string]string{
		"enter": "commit;\n", "g g enter": "select\n  1;\n", "P": block, "g g j P": block, "g g P": "select\n  1;\n",
		"/ s e l e c t enter enter": "select\n  1;\n",
	} {
		got, effects := play(state, keys(typed))
		if puts := only[PutText](effects); len(puts) != 1 || puts[0].Text != want || puts[0].Path != "/q/local.sql" {
			t.Errorf("%q: %+v, want %q", typed, puts, want)
		}
		if got.Detail.Open || got.Focus != Query || len(only[RunQuery](effects)) > 0 || !got.ResultsHidden {
			t.Errorf("%q: open %v, focus %s, %v", typed, got.Detail.Open, got.Focus, effects)
		}
	}
	if got, effects := play(state, keys("g g j j enter")); len(only[PutText](effects)) > 0 || !got.Detail.Open || got.Notice == "" {
		t.Errorf("what was left out: %v", effects)
	}
	stopped, _ := play(state, []Event{EditorExited{Problem: "crash"}})
	if got, effects := play(stopped, keys("enter")); len(only[PutText](effects)) > 0 || !strings.Contains(got.Notice, "Neovim") {
		t.Errorf("without Neovim: %v", effects)
	}
	empty, _ := play(recording(), []Event{ListRequested{List: PastRuns}, HistoryLoaded{ID: 1}})
	if _, effects := play(empty, keys("enter P y c")); len(effects) > 0 {
		t.Errorf("empty: %v", effects)
	}
}
