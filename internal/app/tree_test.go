package app

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
)

var store = db.Schema{Current: "shop", Others: "Other databases", Tables: []db.Table{
	{Namespace: "shop", Name: "customers", Columns: []db.Column{{Name: "id", Type: "int"}, {Name: "email", Type: "text"}}},
	{Namespace: "shop", Name: "orders", Columns: []db.Column{{Name: "id", Type: "int"}}},
	{Namespace: "shop", Name: "recent", View: true, Columns: []db.Column{{Name: "id", Type: "int"}}},
	{Namespace: "mysql", Name: "user", Columns: []db.Column{{Name: "Host", Type: "char"}}},
}, Objects: []db.Object{cleanUp, nightly, {Namespace: "jobs", Kind: db.Procedure, Name: "only"}}}

// browsing is connected to the store, with the connection selected.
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
local <
  Tables 2
    customers
    orders
  Views 1
  Procedures 1
  Events 1
  Other databases 2
a/b`},
		{"enter opens a table", "j j enter", `
local
  Tables 2
    customers <
      id int
      email text
    orders
  Views 1
  Procedures 1
  Events 1
  Other databases 2
a/b`},
		{"and closes it, l and h do too", "j j enter enter j l j h h j", `
local
  Tables 2
    customers
    orders
  Views 1 <
  Procedures 1
  Events 1
  Other databases 2
a/b`},
		{"h on a column goes to its table", "j j l j j h", `
local
  Tables 2
    customers <
      id int
      email text
    orders
  Views 1
  Procedures 1
  Events 1
  Other databases 2
a/b`},
		{"enter on a column closes its table", "j j l j j enter", `
local
  Tables 2
    customers <
    orders
  Views 1
  Procedures 1
  Events 1
  Other databases 2
a/b`},
		{"a closed group", "j h", `
local
  Tables 2 <
  Views 1
  Procedures 1
  Events 1
  Other databases 2
a/b`},
		{"views", "j h j l j l", `
local
  Tables 2
  Views 1
    recent <
      id int
  Procedures 1
  Events 1
  Other databases 2
a/b`},
		{"procedures and events", "j h j j l j l j l j h", `
local
  Tables 2
  Views 1
  Procedures 1
    clean_up
  Events 1 <
    clean_up
  Other databases 2
a/b`},
		{"other databases", "j h j j j j l j j l j", `
local
  Tables 2
  Views 1
  Procedures 1
  Events 1
  Other databases 2
    jobs
    mysql
      Tables 1 <
        user
a/b`},
		{"a closed connection", "h", "\nlocal <\na/b"},
		{"open again", "h enter h l h", "\nlocal <\na/b"},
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
	if want := "local <\n  Databases 3\n    jobs\n    mysql\n    shop\na/b"; outline(state) != want {
		t.Errorf("got:\n%s\nwant:\n%s", outline(state), want)
	}
	state, _ = play(browsing(), []Event{SchemaLoaded{Connection: 1, Schema: db.Schema{Current: "shop"}}})
	if want := "local <\n  Tables 0\na/b"; outline(state) != want {
		t.Errorf("empty database, got:\n%s\nwant:\n%s", outline(state), want)
	}
	views := db.Schema{Current: "shop", Others: "Other databases", Tables: []db.Table{{Namespace: "stats", Name: "v", View: true}}}
	state, _ = play(browsing(), append([]Event{SchemaLoaded{Connection: 1, Schema: views}}, keys("G k l j l")...))
	if want := "local\n  Tables 0\n  Other databases 1\n    stats <\n      Views 1\na/b"; outline(state) != want {
		t.Errorf("only views elsewhere, got:\n%s\nwant:\n%s", outline(state), want)
	}
	if state = connected(); outline(state) != "local <\na/b" {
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
	if got, want := at("j j j l", append([]db.Table{{Namespace: "shop", Name: "added"}}, store.Tables[:2]...)...),
		"local\n  Tables 3\n    added\n    customers\n    orders <\n      id int\na/b"; got != want {
		t.Errorf("after adding one, got:\n%s\nwant:\n%s", got, want)
	}
	if got, want := at("j j j l j", store.Tables[0]), "local\n  Tables 1 <\n    customers\na/b"; got != want {
		t.Errorf("after dropping the selected one, got:\n%s\nwant:\n%s", got, want)
	}
	seen, _ := play(browsing(), keys("j j"))
	lost, _ := play(browsing(), append(keys("j j"), QueryRequested{Text: "x", Selected: true, For: ToRun}, QueryFailed{ID: 1, ConnectionLost: true}))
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

// Whatever happens, the selection is on a line that is there and in sight, and
// every line hangs under one a level up.
func TestTreeHoldsTogether(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	pool := []string{"j", "j", "j", "k", "l", "l", "h", "enter", "G", "g g", "ctrl+d", "ctrl+u", "i", "s", "p", "p", "esc", "ctrl+w j", "ctrl+w h", "/", "/ c", "/ e enter", "n", "N", "enter", "backspace"}
	for range 300 {
		state := browsing()
		var typed []string
		for range 60 {
			var event []Event
			switch random.IntN(12) {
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
			default:
				key := pool[random.IntN(len(pool))]
				typed, event = append(typed, key), keys(key)
			}
			state, _ = play(state, event)
			rows, at := Tree(state), -1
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
	first, _ := play(browsing(), keys("j j l"))
	before := outline(first)
	_, _ = play(first, keys("h j l k h"))
	if outline(first) != before {
		t.Error("an old state changed")
	}
}

func TestSidebarContexts(t *testing.T) {
	for typed, want := range map[string]keymap.Context{
		"": keymap.Branch, "j": keymap.Branch, "j j": keymap.Table, "j j l j": keymap.Table, "j h j j": keymap.Branch, "j h j j l j": keymap.Routine, "j h j j j l j": keymap.Routine, "G": keymap.List, "G k": keymap.Branch,
	} {
		if state, _ := play(browsing(), keys(typed)); KeyContext(state) != want {
			t.Errorf("after %q: %s, want %s", typed, KeyContext(state), want)
		}
	}
	// Connecting elsewhere works from the bottom of the tree.
	if _, effects := play(browsing(), keys("G enter")); len(effects) == 0 || !reflect.DeepEqual(effects[0], CloseConnection{ID: 1}) {
		t.Errorf("effects %#v", effects)
	}
}
