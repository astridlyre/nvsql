package app

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
)

var store = db.Schema{Current: "shop", Others: "Other databases", Tables: []db.Table{
	{Namespace: "shop", Name: "customers", Columns: []db.Column{{Name: "id", Type: "int"}, {Name: "email", Type: "text"}}},
	{Namespace: "shop", Name: "orders", Columns: []db.Column{{Name: "id", Type: "int"}}},
	{Namespace: "shop", Name: "recent", View: true, Columns: []db.Column{{Name: "id", Type: "int"}}},
	{Namespace: "mysql", Name: "user", Columns: []db.Column{{Name: "Host", Type: "char"}}},
}, Objects: []db.Object{cleanUp, nightly, {Namespace: "jobs", Kind: db.Procedure, Name: "only"}}}

// browsing is connected to the store, with the first line selected.
func browsing() State {
	state, _ := play(connected(), append([]Event{SchemaLoaded{Connection: 1, Schema: store}}, keys("ctrl+w h")...))
	return state
}

// outline writes the tree down, with the selected line marked.
func outline(state State) string {
	var lines []string
	for _, row := range Tree(state) {
		line := strings.Repeat("  ", row.Depth) + strings.TrimSpace(row.Label+" "+row.Detail)
		if row.Node == state.Selected {
			line += " <"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func TestTree(t *testing.T) {
	tests := []struct{ name, typed, want string }{
		{"tables show at once", "", `
Tables 2 <
  customers
  orders
Views 1
Procedures 1
Events 1
Other databases 2`},
		{"enter opens a table", "j enter", `
Tables 2
  customers <
    id int
    email text
  orders
Views 1
Procedures 1
Events 1
Other databases 2`},
		{"and closes it, l and h do too", "j enter enter j l j h h j", `
Tables 2
  customers
  orders
Views 1 <
Procedures 1
Events 1
Other databases 2`},
		{"h on a column goes to its table", "j l j j h", `
Tables 2
  customers <
    id int
    email text
  orders
Views 1
Procedures 1
Events 1
Other databases 2`},
		{"enter on a column closes its table", "j l j j enter", `
Tables 2
  customers <
  orders
Views 1
Procedures 1
Events 1
Other databases 2`},
		{"a closed group", "h", `
Tables 2 <
Views 1
Procedures 1
Events 1
Other databases 2`},
		{"views", "h j l j l", `
Tables 2
Views 1
  recent <
    id int
Procedures 1
Events 1
Other databases 2`},
		{"procedures and events", "h j j l j l j l j h", `
Tables 2
Views 1
Procedures 1
  clean_up
Events 1 <
  clean_up
Other databases 2`},
		{"other databases", "h j j j j l j j l j", `
Tables 2
Views 1
Procedures 1
Events 1
Other databases 2
  jobs
  mysql
    Tables 1 <
      user`},
		{"h at the top has nowhere to go", "j j j h h", `
Tables 2
  customers
  orders
Views 1 <
Procedures 1
Events 1
Other databases 2`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state, effects := play(browsing(), keys(tt.typed))
			if got := "\n" + outline(state); got != tt.want {
				t.Errorf("got:%s\nwant:%s", got, tt.want)
			}
			if effects != nil {
				t.Errorf("effects %#v", effects)
			}
		})
	}
}

func TestTreeWithoutACurrentDatabase(t *testing.T) {
	schema := db.Schema{Others: "Databases", Tables: store.Tables, Objects: store.Objects}
	state, _ := play(browsing(), []Event{SchemaLoaded{Connection: 1, Schema: schema}})
	if want := "Databases 3\n  jobs\n  mysql\n  shop <"; outline(state) != want {
		t.Errorf("got:\n%s\nwant:\n%s", outline(state), want)
	}
	state, _ = play(browsing(), []Event{SchemaLoaded{Connection: 1, Schema: db.Schema{Current: "shop"}}})
	if want := "Tables 0 <"; outline(state) != want {
		t.Errorf("empty database, got:\n%s\nwant:\n%s", outline(state), want)
	}
	views := db.Schema{Current: "shop", Others: "Other databases", Tables: []db.Table{{Namespace: "stats", Name: "v", View: true}}}
	state, _ = play(browsing(), append([]Event{SchemaLoaded{Connection: 1, Schema: views}}, keys("G l j l")...))
	if want := "Tables 0\nOther databases 1\n  stats <\n    Views 1"; outline(state) != want {
		t.Errorf("only views elsewhere, got:\n%s\nwant:\n%s", outline(state), want)
	}
	if state = connected(); outline(state) != "" {
		t.Errorf("not loaded yet, got:\n%s", outline(state))
	}
}

// Statements change the schema while the sidebar is open.
func TestTreeSurvivesReloading(t *testing.T) {
	at := func(typed string, tables ...db.Table) string {
		state, _ := play(browsing(), keys(typed))
		state, _ = play(state, []Event{SchemaLoaded{Connection: 1, Schema: db.Schema{Current: "shop", Tables: tables}}})
		return outline(state)
	}
	if got, want := at("j j l", append([]db.Table{{Namespace: "shop", Name: "added"}}, store.Tables[:2]...)...),
		"Tables 3\n  added\n  customers\n  orders <\n    id int"; got != want {
		t.Errorf("after adding one, got:\n%s\nwant:\n%s", got, want)
	}
	if got, want := at("j j l j", store.Tables[0]), "Tables 1 <\n  customers"; got != want {
		t.Errorf("after dropping the selected one, got:\n%s\nwant:\n%s", got, want)
	}
	seen, _ := play(browsing(), keys("j"))
	lost, _ := play(browsing(), append(keys("j"), QueryRequested{Text: "x", Selected: true, For: ToRun}, QueryFailed{ID: 1, ConnectionLost: true}))
	if got := outline(lost); got != outline(seen) { // it is still there, and one query away
		t.Errorf("after losing the connection, got:\n%s", got)
	}
}

func TestSchemaProblemsAreShown(t *testing.T) {
	state, _ := play(browsing(), []Event{SchemaFailed{Connection: 1, Problem: "too slow"}})
	if !strings.Contains(state.Notice, "too slow") || len(state.Schema.Tables) == 0 {
		t.Errorf("notice %q, kept %v", state.Notice, state.Schema)
	}
	if state, _ = play(browsing(), []Event{SchemaFailed{Connection: 9, Problem: "too slow"}}); state.Notice != "" {
		t.Errorf("a late one: %q", state.Notice)
	}
}

// The lines are kept between events, so each thing they are made from has to count.
func TestLinesAreNeverOld(t *testing.T) {
	before, _ := play(browsing(), []Event{EditorRedrew{}})
	if !before.lines.fit(before) {
		t.Fatal("nothing is kept")
	}
	for name, change := range map[string]func(*State){
		"tables":     func(s *State) { s.Schema.Tables = s.Schema.Tables[:1] },
		"objects":    func(s *State) { s.Schema.Objects = nil },
		"current":    func(s *State) { s.Schema.Current = "mysql" },
		"heading":    func(s *State) { s.Schema.Others = "Schemas" },
		"open":       func(s *State) { *s = setOpen(*s, s.Selected, !isOpen(*s, s.Selected)) },
		"connection": func(s *State) { s.Connection.Profile = 1 },
		"the list":   func(s *State) { s.Choice.Open = true },
	} {
		after := before
		if change(&after); after.lines.fit(after) {
			t.Errorf("%s: the old lines still show", name)
		}
	}
}

// Each key and each frame of Neovim comes by here, whatever is in the sidebar.
func TestManyTablesAreCheap(t *testing.T) {
	huge := db.Schema{Current: "shop"}
	for i := range 50_000 {
		huge.Tables = append(huge.Tables, db.Table{Namespace: "shop", Name: fmt.Sprint("table_", i), Columns: []db.Column{{Name: "id"}}})
	}
	state, _ := play(browsing(), []Event{SchemaLoaded{Connection: 1, Schema: huge}})
	if rows := len(Tree(state)); rows < 50_000 {
		t.Fatalf("only %d lines", rows)
	}
	best := func(work func()) time.Duration {
		took := time.Hour
		for range 9 {
			begin := time.Now()
			work()
			took = min(took, time.Since(begin))
		}
		return took
	}
	building := best(func() { tree(state, func(n Node) bool { return isOpen(state, n) }) })
	for name, event := range map[string]Event{"a frame": EditorRedrew{}, "a key": KeyPressed{Key: "j"}, "a size": Resized{Width: 99, Height: 30}} {
		if took := best(func() { Update(state, event) }); took > building/3 {
			t.Errorf("%s takes %v, and to make all lines %v", name, took, building)
		}
	}
	if took := best(func() { Tree(state) }); took > building/20 {
		t.Errorf("drawing takes %v", took)
	}
}

// Whatever happens, the selection is on a line that is there and in sight, and
// every line hangs under one a level up.
func TestTreeHoldsTogether(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	pool := []string{"j", "j", "j", "k", "l", "l", "h", "enter", "G", "g g", "ctrl+d", "ctrl+u", "i", "s", "p", "p", "esc", "ctrl+w j", "ctrl+w h", "/", "/ c", "/ e enter", "n", "N", "enter", "backspace", "-", "X", "q"}
	for range 600 {
		state := browsing()
		var typed []string
		for range 60 {
			var event []Event
			switch random.IntN(16) {
			case 0:
				tables := append([]db.Table(nil), store.Tables...)
				random.Shuffle(len(tables), func(i, j int) { tables[i], tables[j] = tables[j], tables[i] })
				schema := store
				schema.Tables = tables[:random.IntN(len(tables)+1)]
				schema.Objects = store.Objects[:random.IntN(len(store.Objects)+1)]
				schema.Current = []string{"shop", "mysql", ""}[random.IntN(3)]
				event = []Event{SchemaLoaded{Connection: state.Connection.ID, Schema: schema}}
			case 1:
				event = []Event{Resized{Width: 30 + random.IntN(100), Height: 3 + random.IntN(30)}}
			case 2:
				if state.Connection.Status == Connecting {
					event = []Event{ConnectionOpened{ID: state.Connection.ID}}
				}
			case 3:
				if random.IntN(4) == 0 {
					event = []Event{ConnectionChecked{ID: state.Connection.ID, Problem: "gone"}}
				}
			default:
				key := pool[random.IntN(len(pool))]
				typed, event = append(typed, key), keys(key)
			}
			state, _ = play(state, event)
			rows, at := Tree(state), -1
			if fresh := tree(state, func(n Node) bool { return isOpen(state, n) }); len(rows)+len(fresh) > 0 && !reflect.DeepEqual(rows, fresh) {
				t.Fatalf("after %q: these lines are old:\n%s", typed, outline(state))
			}
			seen := map[Node]bool{}
			for i, row := range rows {
				if row.Node == state.Selected {
					at = i
				}
				if seen[row.Node] || i == 0 && row.Depth != 0 || i > 0 && row.Depth > rows[i-1].Depth+1 {
					t.Fatalf("after %q: broken at %d:\n%s", typed, i, outline(state))
				}
				seen[row.Node] = true
			}
			for _, row := range rows { // one or the other, never both
				if (row.Node == Node{Profile: row.Node.Profile}) != ListsConnections(state) {
					t.Fatalf("after %q: a mixture:\n%s", typed, outline(state))
				}
			}
			if len(rows) == 0 && !ListsConnections(state) && state.Selected == (Node{Profile: state.Connection.Profile}) {
				continue
			}
			if at < 0 {
				t.Fatalf("after %q: %+v is not in\n%s", typed, state.Selected, outline(state))
			}
			if inside, ok := insideOf(state, Sidebar); ok && inside.Height > 0 &&
				(at < state.SidebarTop || at >= state.SidebarTop+ListHeight(inside)) {
				t.Fatalf("after %q: line %d is out of sight, from %d, height %d", typed, at, state.SidebarTop, inside.Height)
			}
		}
	}
}

func TestOpeningLeavesOldStatesAlone(t *testing.T) {
	first, _ := play(browsing(), keys("j l"))
	before := outline(first)
	_, _ = play(first, keys("h j l k h"))
	if outline(first) != before {
		t.Error("an old state changed")
	}
}

func TestSidebarContexts(t *testing.T) {
	for typed, want := range map[string]keymap.Context{
		"": keymap.Branch, "j": keymap.Table, "j l j": keymap.Table, "h j j": keymap.Branch, "h j j l j": keymap.Routine, "h j j j l j": keymap.Routine, "G": keymap.Branch, "-": keymap.Switching,
	} {
		if state, _ := play(browsing(), keys(typed)); KeyContext(state) != want {
			t.Errorf("after %q: %s, want %s", typed, KeyContext(state), want)
		}
	}
	if _, effects := play(browsing(), keys("- j enter")); len(effects) == 0 || !reflect.DeepEqual(effects[0], CloseConnection{ID: 1}) {
		t.Errorf("effects %#v", effects)
	}
}

// Every kind of thing a database may list has a place in the tree, and its rows can be
// looked into if it has any.
func TestEveryKindHasAGroup(t *testing.T) {
	schema := db.Schema{Current: "shop", Tables: []db.Table{
		{Namespace: "shop", Name: "t"}, {Namespace: "shop", Name: "v", View: true}, {Namespace: "shop", Name: "m", View: true, Stored: true},
	}}
	for _, kind := range []db.ObjectKind{db.Function, db.Procedure, db.Event} {
		schema.Objects = append(schema.Objects, db.Object{Namespace: "shop", Kind: kind, Name: string(kind)})
	}
	want := map[db.ObjectKind]string{db.BaseTable: "t", db.View: "v", db.MaterializedView: "m", db.Function: "function", db.Procedure: "procedure", db.Event: "event"}
	if len(want) != len(groups) {
		t.Errorf("%d groups, %d kinds", len(groups), len(want))
	}
	for _, group := range groups {
		things := contents(schema, "shop", group.kind)
		if len(things) != 1 || things[0].Name != want[group.kind] {
			t.Errorf("%s: %+v", group.title, things)
		}
	}
}
