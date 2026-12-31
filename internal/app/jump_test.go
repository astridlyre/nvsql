package app

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/sqltext"
)

// referring is a store whose orders refer to other tables.
func referring() State {
	state := lookable()
	state.Profiles[0].Syntax.Quotes = append(state.Profiles[0].Syntax.Quotes, sqltext.Quote{Open: '\'', Close: '\'', Backslash: true})
	state.Profiles[0].Syntax.Bytes = "x'<hex>'"
	state.Schema.Tables = slices.Clone(state.Schema.Tables)
	orders := &state.Schema.Tables[1]
	key := func(namespace, name, from, to string) db.Reference {
		return db.Reference{Other: db.Object{Namespace: namespace, Kind: db.BaseTable, Name: name}, From: strings.Fields(from), To: strings.Fields(to)}
	}
	orders.RefersTo = []db.Reference{
		key("shop", "parts", "shop nr", "s n"), key("shop", "customers", "shop", "id"),
		key("shop", "customers", "NOTE", "email"), key("mysql", "user", "raw", "Host"), key("shop", "orders", "parent", "id"),
		key("shop", "customers", "hidden", "id"), key("shop", "customers", "broken", ""),
	}
	return state
}

// aRow is an order, as "select *" gives it.
func aRow() db.Result {
	return db.Result{Columns: []string{"id", "shop", "nr", "note", "raw", "parent", "broken"}, Rows: [][]db.Value{
		{{Kind: db.Number, Text: "1"}, {Kind: db.Number, Text: "7"}, {Kind: db.Number, Text: "8"}, {Kind: db.Text, Text: "it's"}, {Kind: db.Binary, Text: "\x00\xff"}, {}, {Kind: db.Number, Text: "3"}},
		{{Kind: db.Number, Text: "2"}, {}, {Kind: db.Number, Text: "9"}, {Kind: db.Text, Text: "x"}, {}, {Kind: db.Number, Text: "1"}, {}},
	}}
}

// inRows looks into the orders, with the focus on the first value.
func inRows() State {
	state, _ := play(referring(), append(keys("j j p"), QueryFinished{ID: 1, Result: aRow()}))
	state, _ = play(state, keys("ctrl+w l ctrl+w j"))
	return state
}

func TestJump(t *testing.T) {
	for typed, want := range map[string]string{
		"l":           "customers: select * from `shop`.`customers` where `id` = 7", // rather than the key with two columns
		"l l":         "parts: select * from `shop`.`parts` where `s` = 7 and `n` = 8",
		"l l l":       "customers: select * from `shop`.`customers` where `email` = 'it''s'",
		"l l l l":     "user: select * from `mysql`.`user` where `Host` = x'00ff'",
		"j l l l l l": "orders: select * from `shop`.`orders` where `id` = 1",
		"":            "", // refers to nothing
		"j l":         "", // null
		"j l l":       "", // half of it is null
		"$":           "", // a key we don't fully know
	} {
		at, _ := play(inRows(), keys(typed))
		if context := KeyContext(at); (context == keymap.Referring) != (want != "") {
			t.Errorf("%q: keys of %s", typed, context)
		}
		for _, way := range []string{"g d", "enter g d"} { // also from the whole row
			state, effects := play(at, keys(way))
			got := queries(effects)
			if want == "" {
				if len(got) > 0 || state.Notice == "" || state.Run.ID != at.Run.ID {
					t.Errorf("%q %q: %v, notice %q", typed, way, got, state.Notice)
				}
				continue
			}
			if len(got) != 1 || state.Run.Title+": "+got[0].Statement != want || state.Focus != Results || got[0].Limit != queryLimit {
				t.Errorf("%q %q: %+v, focus %s\nwant %s", typed, way, got, state.Focus, want)
			}
		}
	}
}

// However far one goes, esc leads back step by step, each time to the same value.
func TestJumpsLeadBack(t *testing.T) {
	own, _ := play(referring(), []Event{request, QueryFinished{ID: 1, Result: table(3, 1)}})
	first, _ := play(own, append(keys("ctrl+w h j j p"), QueryFinished{ID: 2, Result: aRow()}))
	first, _ = play(first, keys("ctrl+w l ctrl+w j j l l l l l"))
	second, _ := play(first, append(keys("g d"), QueryFinished{ID: 3, Result: aRow()}))
	second, _ = play(second, keys("l"))
	third, _ := play(second, append(keys("g d"), QueryFinished{ID: 4, Result: table(1, 1)}))
	for _, want := range []State{second, first, own} {
		third, _ = play(third, keys("esc"))
		if !reflect.DeepEqual(third.Run, want.Run) || third.ResultsHidden || third.Focus != Results {
			t.Fatalf("back at %d, row %d, column %d, focus %s", third.Run.ID, third.Run.Row, third.Run.Column, third.Focus)
		}
	}
	// Two ways on from the same state don't get into each other's way back.
	stepped, _ := play(second, append(keys("g d"), QueryFinished{ID: 4, Result: aRow()}))
	stepped, _ = play(stepped, keys("esc"))
	one, _ := play(stepped, keys("g d"))
	before := one.Behind[2].Column
	if other, _ := play(stepped, keys("l l g d")); one.Behind[2].Column != before || other.Behind[2].Column == before {
		t.Errorf("columns %d and %d, was %d", one.Behind[2].Column, other.Behind[2].Column, before)
	}
	// The next table from the sidebar starts anew.
	again, _ := play(second, append(keys("ctrl+w h k p"), QueryFinished{ID: 4, Result: table(1, 1)}))
	if again, _ = play(again, keys("esc")); !reflect.DeepEqual(again.Run, own.Run) {
		t.Errorf("back at %d", again.Run.ID)
	}
	// Without a result of one's own nothing is left in the end.
	alone, _ := play(inRows(), append(keys("l g d"), QueryFailed{ID: 2, Problem: "denied"}))
	alone, _ = play(alone, keys("esc"))
	if alone.Run.ID != 1 || KeyContext(alone) != keymap.Referring {
		t.Errorf("after a failure at %d, keys of %s", alone.Run.ID, KeyContext(alone))
	}
	if alone, _ = play(alone, keys("esc")); !alone.ResultsHidden || alone.Focus != Sidebar || alone.Run.Status != NotRun {
		t.Errorf("focus %s, hidden %v", alone.Focus, alone.ResultsHidden)
	}
	// A total that comes late belongs to the rows it was counted for.
	counted, _ := play(second, []Event{RowsCounted{Run: 2, Rows: 555}})
	if back, _ := play(counted, keys("esc")); back.Run.Total != 555 || second.Behind[1].Total != 0 {
		t.Errorf("total %d, and %d before", back.Run.Total, second.Behind[1].Total)
	}
}

func TestNoJump(t *testing.T) {
	at, _ := play(inRows(), keys("l"))
	refused := func(name string, state State) {
		t.Helper()
		if after, effects := play(state, keys("g d")); len(queries(effects)) > 0 || after.Notice == "" {
			t.Errorf("%s: %v, notice %q", name, queries(effects), after.Notice)
		}
	}
	// We don't know what the columns of the user's own query are.
	own, _ := play(referring(), []Event{request, QueryFinished{ID: 1, Result: aRow()}})
	own, _ = play(own, keys("ctrl+w l ctrl+w j l"))
	refused("own query", own)
	// The same names could mean something else there.
	elsewhere := at
	elsewhere.Run.Profile = "another"
	refused("rows of another connection", elsewhere)
	counting := at
	counting.Run.Result.Rows = nil
	refused("no rows", counting)
	planning := at
	planning.Planning = Planning{ID: 9, Active: true, Connection: 1}
	refused("busy", planning)
	// What covers the rows isn't those rows.
	about, _ := play(at, append(keys("ctrl+w h I"), Inspected{ID: 1, About: related()}))
	refused("a whole row of something else", func() State { s, _ := play(about, keys("g g enter")); return s }())
}

func TestJumpSaysWhy(t *testing.T) {
	unnamed := inRows()
	unnamed.Schema = db.Schema{}
	if got, _ := play(unnamed, keys("g d")); !strings.Contains(got.Notice, "names of this database") {
		t.Errorf("before the names are loaded: %q", got.Notice)
	}
	for typed, want := range map[string]string{"g d": "id doesn't refer", "j l g d": "shop is null", "j l l g d": "shop is null"} {
		if state, _ := play(inRows(), keys(typed)); !strings.Contains(state.Notice, want) {
			t.Errorf("%q: %q", typed, state.Notice)
		}
	}
}

func TestJumpAfterReconnecting(t *testing.T) {
	dropped, _ := play(inRows(), keys("l"))
	dropped.Connection.Status = Dropped
	for typed, want := range map[string]int{"": 1, "l": 0, "j": 0, "ctrl+w h": 0, "esc": 0} {
		state, effects := play(dropped, keys("g d"))
		if len(queries(effects)) > 0 || !state.Connection.Reopening {
			t.Fatalf("%v", effects)
		}
		state, _ = play(state, keys(typed))
		_, effects = play(state, []Event{ConnectionOpened{ID: state.Connection.ID}})
		if got := queries(effects); len(got) != want || want == 1 && !strings.HasSuffix(got[0].Statement, "`id` = 7") {
			t.Errorf("after %q: %v", typed, got)
		}
	}
}

// In whatever order looks, jumps, failures and steps back come, the user's own
// result is at the end of the way, and every step leads to where it began.
func TestNoJumpLosesTheResult(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 2)) //nolint:gosec // only picks keys
	pool := []string{"g d", "l g d", "G 0 l l l l l g d", "G 0 l l l l l g d", "G 0 l l l l l g d", "l", "h", "j", "k", "enter", "esc", "q", "ctrl+w h p", "ctrl+w h I esc", "ctrl+w l ctrl+w j", "ctrl+w l ctrl+w j", "answer", "answer", "answer", "fail", "count"}
	start, _ := play(referring(), []Event{request, QueryFinished{ID: 1, Result: table(5, 2)}})
	start, _ = play(start, append(keys("ctrl+w h j j p"), QueryFinished{ID: 2, Result: aRow()}))
	deepest := 0
	for range 500 {
		state, typed := start, []string{}
		for range 40 {
			key := pool[random.IntN(len(pool))]
			typed = append(typed, key)
			switch key {
			case "answer":
				state, _ = play(state, []Event{QueryFinished{ID: state.Run.ID, Result: aRow()}})
			case "fail":
				state, _ = play(state, []Event{QueryFailed{ID: state.Run.ID, Problem: "no"}})
			case "count":
				state, _ = play(state, []Event{RowsCounted{Run: 2, Rows: 5}})
			default:
				state, _ = play(state, keys(key))
			}
			deepest = max(deepest, len(state.Behind))
			if (state.Run.Title != "") != (len(state.Behind) > 0) {
				t.Fatalf("after %q: %q with %d behind it", typed, state.Run.Title, len(state.Behind))
			}
		}
		state, _ = play(state, []Event{QueryFinished{ID: state.Run.ID, Result: aRow()}})
		for range 3 * len(typed) {
			if state.Run.Title != "" {
				state, _ = play(state, keys("esc"))
			}
		}
		if state.Run.ID != 1 || !reflect.DeepEqual(state.Run.Result, start.Behind[0].Result) {
			t.Fatalf("after %q: at %d", typed, state.Run.ID)
		}
	}
	if deepest < 4 {
		t.Errorf("never went deeper than %d", deepest)
	}
}

// The overview of several statements comes back too, but only at the very end.
func TestJumpsAboveAnOverview(t *testing.T) {
	state := referring()
	state.Batch = Batch{Runs: []Run{{ID: 1, Status: Succeeded}, {ID: 2, Status: Succeeded}}, At: 1, Shown: true}
	state.Run, state.Runs = state.Batch.Runs[1], 2
	state, _ = play(state, append(keys("j j p"), QueryFinished{ID: 3, Result: aRow()}))
	state, _ = play(state, append(keys("ctrl+w l ctrl+w j l g d"), QueryFinished{ID: 4, Result: table(1, 1)}))
	if state, _ = play(state, keys("esc")); state.Run.ID != 3 || state.Batch.Shown {
		t.Errorf("one step back: %d, overview %v", state.Run.ID, state.Batch.Shown)
	}
	if state, _ = play(state, keys("esc")); state.Run.ID != 2 || !state.Batch.Shown {
		t.Errorf("two steps back: %d, overview %v", state.Run.ID, state.Batch.Shown)
	}
}

// ctrl+o is Vim's key for the way back. The editor keeps its own.
func TestCtrlOGoesBack(t *testing.T) {
	jumped, _ := play(inRows(), append(keys("l g d"), QueryFinished{ID: 2, Result: aRow()}))
	about, _ := play(browsing(), append(keys("j I"), Inspected{ID: 1, About: related()}))
	list := inRows()
	list.Profiles = slices.Clone(list.Profiles)
	list.Profiles[0].History, list.HistoryDir = true, "/h"
	list, _ = play(list, keys("g l"))
	whole, _ := play(jumped, keys("enter"))
	for name, state := range map[string]State{"a jump": jumped, "a look": inRows(), "about": about, "a list": list, "a whole row": whole} {
		back, _ := play(state, keys("ctrl+o"))
		if want, _ := play(state, keys("esc")); !reflect.DeepEqual(back, want) || reflect.DeepEqual(back, state) {
			t.Errorf("%s: at %d, focus %s", name, back.Run.ID, back.Focus)
		}
	}
	editing, _ := play(jumped, keys("ctrl+w k"))
	if after, effects := play(editing, keys("ctrl+o")); len(only[SendKeys](effects)) != 1 || after.Run.ID != 2 {
		t.Errorf("in the editor: %v", effects)
	}
}

// A result stays while its connection is opened again by hand. Until that has worked,
// nobody can answer.
func TestNoJumpWithoutAConnection(t *testing.T) {
	for _, state := range []State{inRows(), traceable()} {
		state, _ = play(state, keys("l"))
		for _, status := range []ConnectionStatus{Disconnected, FindingPassword, AskingPassword, Connecting, ConnectionFailed} {
			state.Connection.Status = status
			after, effects := jumpToRow(state)
			if len(effects) > 0 || !strings.HasPrefix(after.Notice, "Not connected.") {
				t.Errorf("%v: %v, %q", status, effects, after.Notice)
			}
		}
	}
}
