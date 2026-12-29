package app

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/keymap"
)

// longPast has more to choose from, oldest first.
func longPast() HistoryLoaded {
	noon := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	event := HistoryLoaded{ID: 1, Now: noon}
	for i, e := range []Entry{
		{Statement: "select * from customers", Outcome: "3 rows"},
		{Statement: "select 1", Outcome: "1 row"},
		{Statement: "begin", Outcome: "done", Batch: "a"},
		{Statement: "delete from old_customers", Outcome: "2 rows affected", Batch: "a"},
		{LeftOut: "may contain a password", Outcome: "failed", Batch: "a"},
		{Statement: "select * from order_items\nwhere id = 3", Outcome: "no such table", Database: "shop"},
		{Statement: "select id from customers", Outcome: "9 rows"},
	} {
		e.When = noon.Add(time.Duration(i-10) * time.Minute)
		event.Entries = append(event.Entries, e)
	}
	return event
}

func inHistory() State {
	state, _ := play(keeping(), []Event{ListRequested{List: PastRuns}, longPast()})
	return state
}

func inSaved() State {
	event := shelf()
	event.Queries = []SavedQuery{
		{Name: "all customers", Text: "select * from customers"}, {Name: "broken", Problem: "too big"},
		{Name: "daily", Text: "select 'customers';"}, {Name: "orders", Text: "select 2"}, {Name: "top customers", Text: "select 3"},
	}
	state, _ := play(keeping(), []Event{ListRequested{List: SavedQueries}, event})
	return state
}

// column is what a list shows in one of its columns.
func column(state State, name string) []string {
	run := Shown(state)
	at := slices.Index(run.Result.Columns, name)
	texts := []string{}
	for _, row := range run.Result.Rows {
		texts = append(texts, row[at].Text)
	}
	return texts
}

func typed(text string) string {
	return strings.TrimSuffix(strings.ReplaceAll(strings.Join(strings.Split(text, ""), " "), "   ", " space "), " ")
}

func TestFilteringTheHistory(t *testing.T) {
	for pattern, want := range map[string][]string{
		// The latest of those that fit equally well comes first.
		"customers": {"select id from customers", "select * from customers", "delete from old_customers"},
		"cust sel":  {"select id from customers", "select * from customers"},
		"oi":        {"select * from order_items where id = 3"},
		"password":  {"left out, may contain a password"},
		"shop":      {"select * from order_items where id = 3"}, // the database
		"no such":   {"select * from order_items where id = 3"}, // the outcome
		"zebra":     {},
	} {
		state, _ := play(inHistory(), keys("f "+typed(pattern)))
		if got := column(state, "statement"); !slices.Equal(got, want) {
			t.Errorf("%q: %q\nwant %q", pattern, got, want)
		}
		if KeyContext(state) != keymap.Filtering || !Filtering(state) || Shown(state).Row != 0 {
			t.Errorf("%q: keys of %s, at %d", pattern, KeyContext(state), Shown(state).Row)
		}
		state, _ = play(state, keys("enter"))
		if got := column(state, "statement"); !slices.Equal(got, want) || KeyContext(state) != keymap.History || Filtering(state) {
			t.Errorf("%q, accepted: %q, keys of %s", pattern, got, KeyContext(state))
		}
	}
	// Those that ran together aren't next to each other any more.
	state, _ := play(inHistory(), keys("f "+typed("customers")))
	if got := column(state, ""); !slices.Equal(got, []string{"", "", "╶"}) {
		t.Errorf("brackets %q", got)
	}
	if got := column(inHistory(), ""); !slices.Equal(got, []string{"", "", "┌", "│", "└", "", ""}) {
		t.Errorf("and before %q", got)
	}
	if state, _ = play(state, keys("esc")); !slices.Equal(column(state, ""), column(inHistory(), "")) {
		t.Errorf("and after %q", column(state, ""))
	}
}

func TestFilteringSavedQueries(t *testing.T) {
	for pattern, want := range map[string][]string{
		"customers": {"all customers", "top customers", "daily"}, // by name first
		"top":       {"top customers"},
		"big":       {"broken"},
		"o":         {"orders", "all customers", "broken", "top customers", "daily"},
	} {
		if state, _ := play(inSaved(), keys("f "+typed(pattern))); !slices.Equal(column(state, "name"), want) {
			t.Errorf("%q: %q\nwant %q", pattern, column(state, "name"), want)
		}
	}
}

// Whatever a key does, it does it with what is selected.
func TestWhatIsFilteredIsWhatIsMeant(t *testing.T) {
	past, _ := play(inHistory(), keys("f "+typed("customers")+" enter j j"))
	if _, effects := play(past, keys("enter")); len(only[PutText](effects)) != 1 || only[PutText](effects)[0].Text != "delete from old_customers;\n" {
		t.Errorf("enter: %+v", effects)
	}
	const block = "begin;\ndelete from old_customers;\n-- left out, may contain a password\n"
	if _, effects := play(past, keys("P")); len(only[PutText](effects)) != 1 || only[PutText](effects)[0].Text != block {
		t.Errorf("P: %+v", effects)
	}
	if after, _ := play(past, keys("s")); !strings.HasPrefix(after.Saving.Query.Text, "delete from old_customers") {
		t.Errorf("s: %+v", after.Saving.Query)
	}
	if _, effects := play(past, keys("y J")); len(only[Copy](effects)) != 1 || strings.Contains(only[Copy](effects)[0].Text, "order_items") {
		t.Errorf("y J copies more than one sees: %+v", effects)
	}

	saved, _ := play(inSaved(), keys("f "+typed("customers")+" enter j"))
	asked, _ := play(saved, keys("D"))
	yes, effects := play(asked, keys("y"))
	if got := only[DeleteQuery](effects); len(got) != 1 || got[0].Name != "top customers" {
		t.Fatalf("deletes %+v", effects)
	}
	gone, _ := play(yes, []Event{QueryDeleted{Name: "top customers"}})
	if got := column(gone, "name"); !slices.Equal(got, []string{"all customers", "daily"}) || Shown(gone).Row != 1 {
		t.Errorf("after deleting: %q at %d", got, Shown(gone).Row)
	}
	all, _ := play(gone, keys("esc"))
	if got := column(all, "name"); !slices.Equal(got, []string{"all customers", "broken", "daily", "orders"}) || Shown(all).Row != 2 {
		t.Errorf("all that is left: %q at %d", got, Shown(all).Row)
	}
	// It was saved again, and the list is read anew: still the same selection.
	again := shelf()
	again.Queries = []SavedQuery{{Name: "a new one for customers"}, {Name: "all customers"}, {Name: "top customers"}, {Name: "zoo"}}
	fresh, _ := play(saved, []Event{again})
	if got := column(fresh, "name"); !slices.Equal(got, []string{"a new one for customers", "all customers", "top customers"}) || got[Shown(fresh).Row] != "top customers" {
		t.Errorf("read anew: %q at %d", got, Shown(fresh).Row)
	}
}

// The list may change behind the prompt. Giving up still leads back to the same query.
func TestTheListChangesWhileFiltering(t *testing.T) {
	asked, _ := play(inSaved(), keys("j j j f t o p")) // on "orders"
	more := shelf()
	more.Queries = []SavedQuery{{Name: "a"}, {Name: "b"}, {Name: "c"}, {Name: "d"}, {Name: "orders"}, {Name: "top"}}
	for name, event := range map[string]Event{"deleted": QueryDeleted{Name: "broken"}, "read anew": more} {
		state, _ := play(asked, append([]Event{event}, keys("esc")...))
		if got := column(state, "name"); got[Shown(state).Row] != "orders" {
			t.Errorf("%s: on %q", name, got[Shown(state).Row])
		}
	}
}

func TestLeavingTheFilter(t *testing.T) {
	start, _ := play(inHistory(), keys("k k")) // on the one from order_items
	at := func(state State) string {
		if rows := column(state, "statement"); len(rows) > 0 {
			return fmt.Sprintf("%d of %d: %s", Shown(state).Row, len(rows), rows[Shown(state).Row])
		}
		return "nothing"
	}
	const began = "4 of 7: left out, may contain a password"
	for keysTyped, want := range map[string]string{
		"f":                          began,
		"f s e l esc":                began,
		"f s e l ctrl+c":             began,
		"f s backspace":              began, // empty again
		"f s backspace backspace":    began, // and closed, as in a search
		"f s e l ctrl+u enter":       began,
		"f z z enter":                "nothing",
		"f z z enter esc":            began,
		"f i d enter j esc":          "5 of 7: select * from order_items where id = 3", // what was selected stays so
		"f i d enter q":              "6 of 7: select id from customers",
		"f i d down enter":           "1 of 2: select * from order_items where id = 3",
		"f i d ctrl+n ctrl+p":        "0 of 2: select id from customers",
		"f i d down down down":       "1 of 2: select * from order_items where id = 3",
		"f i d enter j f esc":        "1 of 2: select * from order_items where id = 3", // the filter before
		"f i d enter f space o i":    "0 of 1: select * from order_items where id = 3", // refined
		"f i d space 3 / 4 ctrl+w":   "0 of 2: select id from customers",               // a word, not a part of a path
		"f i d enter f ctrl+w esc":   "0 of 2: select id from customers",
		"f o i enter f ctrl+u enter": "5 of 7: select * from order_items where id = 3",
	} {
		state, _ := play(start, keys(keysTyped))
		if got := at(state); got != want {
			t.Errorf("%q: %s\nwant %s", keysTyped, got, want)
		}
	}
	for _, typed := range []string{"f backspace", "f s backspace backspace", "f enter", "f esc", "f ctrl+c"} {
		if closed, _ := play(start, keys(typed)); Filtering(closed) || !closed.Detail.Open {
			t.Errorf("%q leaves the prompt open, or the list closed", typed)
		}
	}
	// The first esc shows all again, the second leaves.
	state, _ := play(start, keys("f i d enter esc"))
	if !state.Detail.Open {
		t.Error("it left at once")
	}
	if state, _ = play(state, keys("esc")); state.Detail.Open || state.Focus != Query {
		t.Error("it doesn't leave")
	}
	// Next time it starts with all.
	state, _ = play(start, append(keys("f i d enter enter"), ListRequested{List: PastRuns}))
	id := state.Detail.Run.ID
	loaded := longPast()
	loaded.ID = id
	if state, _ = play(state, []Event{loaded}); len(Shown(state).Result.Rows) != 7 {
		t.Errorf("next time %s", at(state))
	}
}

func TestNothingToFilter(t *testing.T) {
	loading, _ := play(keeping(), []Event{ListRequested{List: PastRuns}})
	empty, _ := play(loading, []Event{HistoryLoaded{ID: 1}})
	for name, state := range map[string]State{"loading": loading, "empty": empty} {
		if after, _ := play(state, keys("f")); Filtering(after) || after.Notice == "" {
			t.Errorf("%s: %q", name, after.Notice)
		}
	}
	failed, _ := play(inSaved(), []Event{QueriesLoaded{ID: 1, Problem: "no permission"}})
	if after, _ := play(failed, keys("f")); Filtering(after) || after.Notice == "" {
		t.Error("filters what doesn't show")
	}
	none, _ := play(inHistory(), keys("f z z enter"))
	for _, typed := range []string{"enter", "P", "s", "y c", "y J", "e j", "j", "k", "G", "ctrl+d", "/", "n"} {
		if after, effects := play(none, keys(typed)); len(effects) > 0 || !after.Detail.Open || after.Saving.Open {
			t.Errorf("%s with nothing there: %v", typed, effects)
		}
	}
	if back, _ := play(none, keys("f backspace")); len(Shown(back).Result.Rows) != 0 || !Filtering(back) {
		t.Error("f doesn't lead back to the filter that finds nothing")
	}
	pasted, _ := play(inHistory(), append(keys("f"), Pasted{Text: "order\n_items"}))
	if got := column(pasted, "statement"); len(got) != 1 {
		t.Errorf("pasted: %q", got)
	}
	// Elsewhere f is no key of ours.
	if after, _ := play(traceable(), keys("f")); Filtering(after) || after.Notice != "" {
		t.Error("in a result")
	}
}

func TestSearchingWhatIsFiltered(t *testing.T) {
	state, _ := play(inHistory(), keys("f "+typed("select")+" enter / "+typed("order")+" enter"))
	if run := Shown(state); run.Result.Rows[run.Row][2].Text != "select * from order_items where id = 3" || len(run.Result.Rows) != 4 {
		t.Errorf("at %d of %d", run.Row, len(run.Result.Rows))
	}
}

// outside is something that happens without a key.
func outside(state State, which int) []Event {
	events := []Event{
		ConnectionChecked{ID: state.Connection.ID, Problem: "gone"}, PasswordMissing{ID: state.Connection.ID}, ConnectionRefused{ID: state.Connection.ID}, EditorExited{Problem: "crash"}, DefinitionClosed{}, EditorReading{Reading: true}, EditorReading{},
		Resized{Width: 60 + which, Height: 10 + which/4}, QuerySaved{Name: "x"}, QueryFinished{ID: state.Run.ID, Result: table(2, 2)},
		ListRequested{List: PastRuns}, ListRequested{List: SavedQueries}, SaveRequested{Text: "select 1", Selected: true}, Pasted{Text: "a\nb"}, request,
	}
	return events[which%len(events) : which%len(events)+1]
}

// In whatever order things happen: what shows is part of the list, a row stands
// for what it says, and without a filter all is as it was.
func TestTheFilterHoldsTogether(t *testing.T) {
	random := rand.New(rand.NewPCG(4, 4)) //nolint:gosec // only picks keys
	pool := []string{"f", "f", "s", "e", "l", "i", "space", "o", "c", "backspace", "ctrl+u", "ctrl+w", "enter", "enter", "esc", "esc", "j", "k", "G", "g g", "down", "up", "/", "n", "D", "y", "ctrl+w h", "ctrl+w l", "ctrl+w j", "ctrl+w k", "g s", "g l", "answer", "answer", "gone", "outside", "outside"}
	filtered, prompts := 0, 0
	for i := range 1500 {
		state := inHistory()
		if i%2 == 0 {
			state = inSaved()
		}
		steps := []string{}
		for range 40 {
			key := pool[random.IntN(len(pool))]
			steps = append(steps, key)
			switch key {
			case "answer":
				past, saved := longPast(), shelf()
				past.ID, saved.ID = state.Detail.Run.ID, state.Detail.Run.ID
				state, _ = play(state, []Event{past, saved})
			case "outside":
				state, _ = play(state, outside(state, random.IntN(100)))
			case "gone":
				state, _ = play(state, []Event{QueryDeleted{Name: "top customers"}})
			default:
				state, _ = play(state, keys(key))
			}
			detail := state.Detail
			over := state.Saving.Open || Asking(state) // these come first, and the filter goes on after them
			if !over && Filtering(state) != (KeyContext(state) == keymap.Filtering) || Filtering(state) && (!detail.Open || state.Focus != Results) {
				t.Fatalf("after %q: filtering %v, keys of %s", steps, Filtering(state), KeyContext(state))
			}
			if Filtering(state) {
				prompts++
			}
			if !detail.Open || detail.List == "" || detail.Run.Status != Succeeded {
				continue
			}
			rows := detail.Run.Result.Rows
			if len(rows) > 0 && (detail.Run.Row < 0 || detail.Run.Row >= len(rows)) || len(detail.Rows) != len(detail.Entries)+len(detail.Queries) {
				t.Fatalf("after %q: row %d of %d, %d in all", steps, detail.Run.Row, len(rows), len(detail.Rows))
			}
			if strings.TrimSpace(detail.Filter.Input.Text) == "" {
				if !reflect.DeepEqual(rows, detail.Rows) {
					t.Fatalf("after %q: %d of %d rows without a filter", steps, len(rows), len(detail.Rows))
				}
			} else {
				filtered++
			}
			for i := range rows {
				at := detail
				at.Run.Row = i
				state.Detail = at
				chosen, ok := pick(state)
				if shown := rows[i][1].Text; !ok || detail.List == SavedQueries && chosen.name != rows[i][0].Text && chosen.problem == "" {
					t.Fatalf("after %q: row %d shows %q, and stands for %+v", steps, i, shown, chosen)
				}
				if shown := rows[i][2].Text; detail.List == PastRuns && chosen.problem == "" && strings.Join(strings.Fields(chosen.text), " ") != shown {
					t.Fatalf("after %q: row %d shows %q, and stands for %+v", steps, i, shown, chosen)
				}
			}
			state.Detail = detail
		}
	}
	if filtered < 1000 || prompts < 1000 {
		t.Errorf("hardly tried: %d and %d", filtered, prompts)
	}
}

// As much as the history can hold, and each key within a picture.
func BenchmarkFilter(b *testing.B) {
	event := HistoryLoaded{ID: 1}
	for i := range 2000 {
		event.Entries = append(event.Entries, Entry{Statement: fmt.Sprintf("select a.customer_id, count(*) from orders_%d a join customers c on c.id = a.customer_id ", i) + strings.Repeat("and some_column in (1, 2, 3) ", 20), Outcome: "1 row"})
	}
	state, _ := play(keeping(), []Event{ListRequested{List: PastRuns}, event})
	state, _ = play(state, keys("f o r d"))
	for b.Loop() {
		_, _ = play(state, keys("e"))
	}
}
