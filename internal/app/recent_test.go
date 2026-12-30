package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/complete"
	"flat9.dev/nvsql/internal/db"
)

func shopTables() db.Schema {
	schema := db.Schema{Current: "shop"}
	for _, name := range []string{"items", "itemsets", "old_items", "order_items"} {
		schema.Tables = append(schema.Tables, db.Table{Namespace: "shop", Name: name})
	}
	return schema
}

// offers is what gets suggested after from.
func offers(state State) string {
	_, effects := play(state, []Event{CompletionRequested{ID: 1, Text: "select * from ", Cursor: 14}})
	var labels []string
	for _, item := range only[OfferCompletions](effects)[0].Completions.Items {
		labels = append(labels, item.Label)
	}
	return strings.Join(labels, " ")
}

// arriving connects anew, and gives the effects of that.
func arriving(state State) (State, []Effect) {
	state.Connection = Connection{ID: state.Connection.ID + 1, Status: Connecting}
	state, effects := play(state, []Event{ConnectionOpened{ID: state.Connection.ID}})
	state, _ = play(state, []Event{SchemaLoaded{Connection: state.Connection.ID, Schema: shopTables()}})
	return state, effects
}

func ran(statements ...string) []Entry {
	var entries []Entry
	for _, statement := range statements {
		entries = append(entries, Entry{Statement: statement, Database: "shop"})
	}
	return entries
}

func TestRecentTables(t *testing.T) {
	state, effects := arriving(recording())
	id := state.Connection.ID
	if got := only[LoadRecent](effects); len(got) != 1 || got[0] != (LoadRecent{Connection: id, Path: historyFile}) {
		t.Fatalf("on connecting: %+v", got)
	}
	const as = "items itemsets old_items order_items"
	if got := offers(state); got != as {
		t.Errorf("before the answer: %s", got)
	}
	past := RecentLoaded{Connection: id, Entries: ran("select * from order_items", "select * from old_items", "select 1", "select * from order_items")}
	loaded, _ := play(state, []Event{past})
	if got := offers(loaded); got != "order_items old_items items itemsets" {
		t.Errorf("from the history: %s", got)
	}
	// What runs now counts at once, whether it works or not.
	now, _ := play(loaded, []Event{one("select * from itemsets"), QueryFinished{ID: loaded.Run.ID + 1, Result: table(1, 1)}})
	if got := offers(now); got != "itemsets order_items old_items items" {
		t.Errorf("after a query: %s", got)
	}
	// Also if the history takes longer than that.
	late, _ := play(state, []Event{one("select * from itemsets"), QueryFailed{ID: state.Run.ID + 1, Problem: "oops"}, past})
	if got := offers(late); got != "itemsets order_items old_items items" {
		t.Errorf("a late history: %s", got)
	}
	// Another connection has its own, and an answer for the one before is ignored.
	other, _ := arriving(now)
	if other, _ = play(other, []Event{past}); offers(other) != as {
		t.Errorf("another connection: %s", offers(other))
	}
	// The connection came back by itself.
	back := now
	back.Connection = Connection{ID: id + 1, Status: Connecting, Reopening: true}
	back, effects = play(back, []Event{ConnectionOpened{ID: id + 1}})
	if len(only[LoadRecent](effects)) != 0 || offers(back) != offers(now) {
		t.Errorf("after a reconnect: %s, %v", offers(back), effects)
	}
	// The names of another database are other names.
	logs, _ := play(state, []Event{RecentLoaded{Connection: id, Entries: []Entry{{Statement: "select * from old_items", Database: "logs"}}}})
	if got := offers(logs); got != as {
		t.Errorf("another database: %s", got)
	}

	off := recording()
	off.Profiles = slices.Clone(off.Profiles)
	off.Profiles[0].History = false
	off, effects = arriving(off)
	if off, _ = play(off, []Event{one("select * from order_items"), QueryFinished{ID: off.Run.ID + 1, Result: table(1, 1)}}); len(only[LoadRecent](effects)) != 0 || offers(off) != as {
		t.Errorf("without a history: %s, %v", offers(off), effects)
	}
}

// The longest history must not hold up anything.
func TestALongHistoryIsReadInPart(t *testing.T) {
	state, _ := arriving(recording())
	var statements []string
	for i := range 4000 {
		statements = append(statements, fmt.Sprintf("select * from t%d where x in (%s)", 1970+i%30, strings.Repeat("1, ", 1300)))
	}
	entries := ran(statements...)
	// The time for the last entries, the best of a few, as other programs may interrupt one.
	reading := func(entries []Entry) time.Duration {
		took := time.Hour
		for range 5 {
			begin := time.Now()
			after, _ := Update(state, RecentLoaded{Connection: state.Connection.ID, Entries: entries})
			took = min(took, time.Since(begin))
			if n := len(after.Recent); n != 30 || after.Recent[0] != (complete.Name{Namespace: "shop", Table: "t1979"}) {
				t.Fatalf("%d tables, first %v", n, after.Recent[0])
			}
		}
		return took
	}
	// How long that is depends on the machine, and on the race detector. Whether it
	// grows with the history doesn't.
	short, long := reading(entries[len(entries)-100:]), reading(entries)
	if long > 5*short {
		t.Errorf("a short history took %v, a long one %v", short, long)
	}
	// However long a session is, the list isn't, and has each table once.
	for i := range 3 * mostRecent {
		state, _ = play(state, []Event{one(fmt.Sprintf("select * from t%d", i%(2*mostRecent))), QueryFinished{ID: state.Run.ID + 1, Result: table(1, 1)}})
	}
	seen := map[complete.Name]bool{}
	for _, name := range state.Recent {
		seen[name] = true
	}
	if len(state.Recent) != mostRecent || len(seen) != mostRecent {
		t.Errorf("%d tables, %d of them different", len(state.Recent), len(seen))
	}
}
