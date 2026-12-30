package app

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
)

var customers = db.Object{Namespace: "shop", Kind: db.BaseTable, Name: "customers"}

var (
	cleanUp = db.Object{Namespace: "shop", Kind: db.Procedure, Name: "clean_up"}
	nightly = db.Object{Namespace: "shop", Kind: db.Event, Name: "clean_up"} // of the same name
)

// indexed has as many indexes as told, and nothing else.
func indexed(indexes int) db.About { return db.About{Indexes: make([]db.Index, indexes)} }

func TestInspecting(t *testing.T) {
	ask := func(id int, object db.Object, aspect Aspect) []Effect {
		return []Effect{Inspect{ID: id, Connection: 1, Object: object, Aspect: aspect}}
	}
	recent := db.Object{Namespace: "shop", Kind: db.View, Name: "recent"}
	tests := []struct {
		name, typed, title string
		want               []Effect
	}{
		{"indexes", "j i", "customers  about", ask(1, customers, About)},
		{"from a column", "j l j j i", "customers  about", ask(1, customers, About)},
		{"a view", "h j l j i", "recent  about", ask(1, recent, About)},
		{"not a procedure", "h j j l j i", "", nil},
		{"not a group", "i s G i s", "", nil},
		{"not a connection", "- i s G i s", "", nil},
	}
	for _, tt := range tests {
		state, effects := play(browsing(), keys(tt.typed))
		if len(effects) > len(tt.want) { // the editor makes room
			effects = effects[:len(tt.want)]
		}
		if len(tt.want) == 0 && len(effects) == 0 {
			effects = nil
		}
		if !reflect.DeepEqual(effects, tt.want) || state.Detail.Title != tt.title || state.Detail.Open != (tt.want != nil) {
			t.Errorf("%s: %#v, detail %+v", tt.name, effects, state.Detail)
		}
		if state.Focus != Sidebar || state.ResultsHidden != (tt.want == nil) {
			t.Errorf("%s: focus %s, results hidden %v", tt.name, state.Focus, state.ResultsHidden)
		}
	}
}

func TestInspectionAnswers(t *testing.T) {
	asked, _ := play(browsing(), keys("j i i"))
	if state, _ := play(asked, []Event{Inspected{ID: 1, About: indexed(1)}}); Shown(state).Status != Running {
		t.Errorf("a late answer was taken: %+v", Shown(state))
	}
	state, _ := play(asked, []Event{Inspected{ID: 2, About: indexed(2)}})
	if Shown(state).Status != Succeeded || len(Shown(state).Result.Rows) != 2 {
		t.Errorf("shown %+v", Shown(state))
	}
	state, _ = play(asked, []Event{InspectionFailed{ID: 2, Problem: "denied"}})
	if Shown(state).Status != Failed || Shown(state).Problem != "denied" {
		t.Errorf("shown %+v", Shown(state))
	}
	state, _ = play(asked, append(keys("esc"), Inspected{ID: 2, About: indexed(1)}))
	if state.Detail.Open || !state.ResultsHidden {
		t.Errorf("closed, but came back: %+v", state.Detail)
	}
	state, _ = play(asked, keys("- j enter"))
	if state.Detail.Open {
		t.Error("still about a table of the old connection")
	}
}

// Looking at a table must not cost anyone a result that took long to get.
func TestDetailKeepsTheResult(t *testing.T) {
	state, _ := play(browsing(), []Event{request, QueryFinished{ID: 1, Result: table(50, 3)}})
	state, _ = play(state, keys("ctrl+w l ctrl+w j G l ctrl+w h"))
	before := state.Run
	state, _ = play(state, append(keys("j I"), Inspected{ID: 1, About: indexed(9)}))
	state, _ = play(state, keys("j j l"))
	if got := Shown(state); got.Row != 2 || got.Column != 2 || len(got.Result.Rows) != 9 {
		t.Errorf("in the detail: %d, %d of %d", got.Row, got.Column, len(got.Result.Rows))
	}
	state, _ = play(state, keys("esc"))
	if !reflect.DeepEqual(Shown(state), before) || state.Focus != Sidebar || state.ResultsHidden {
		t.Errorf("came back as %+v, focus %s", Shown(state), state.Focus)
	}
}

func TestDetailAndQueries(t *testing.T) {
	// A query that is running goes on, can be cancelled, and shows afterwards.
	running, _ := play(browsing(), append([]Event{request}, keys("j I")...))
	if _, effects := play(running, keys("ctrl+c")); !reflect.DeepEqual(effects, []Effect{CancelQuery{ID: 1}}) {
		t.Errorf("ctrl+c: %#v", effects)
	}
	done, _ := play(running, []Event{QueryFinished{ID: 1, Result: table(3, 1)}})
	if !done.Detail.Open {
		t.Error("the result pushed the detail away")
	}
	if done, _ = play(done, keys("esc")); len(Shown(done).Result.Rows) != 3 {
		t.Errorf("shown %+v", Shown(done))
	}
	// Running one is a reason to see its result.
	state, _ := play(browsing(), append(keys("j i"), request))
	if state.Detail.Open {
		t.Error("the detail hides the new query")
	}
}

func TestClosingTheOnlyThingInTheDrawer(t *testing.T) {
	state, _ := play(browsing(), append(keys("j I"), Inspected{ID: 1, About: indexed(1)}))
	state, _ = play(state, keys("esc"))
	if !state.ResultsHidden || state.Focus == Results {
		t.Errorf("an empty drawer stays: focus %s", state.Focus)
	}
}

func TestShowingADefinition(t *testing.T) {
	recent := db.Object{Namespace: "shop", Kind: db.View, Name: "recent"}
	for typed, object := range map[string]db.Object{
		"j s": customers, "j l j s": customers, "h j l j s": recent,
		"h j j l j s": cleanUp, "h j j l j enter": cleanUp, "h j j j l j s": nightly,
	} {
		asked, effects := play(browsing(), keys(typed))
		if want := []Effect{Inspect{ID: 1, Connection: 1, Object: object, Aspect: Definition}}; !reflect.DeepEqual(effects, want) {
			t.Fatalf("%q: %#v", typed, effects)
		}
		if asked.Detail.Open || !asked.ResultsHidden || asked.Focus != Sidebar {
			t.Errorf("%q changed something before there is an answer", typed)
		}
		state, effects := play(asked, []Event{Inspected{ID: 1, Text: "create it"}})
		if want := []Effect{ShowDefinition{Name: object.Name, Text: "create it"}}; !reflect.DeepEqual(effects, want) || state.Focus != Query {
			t.Errorf("%q: %#v, focus %s", typed, effects, state.Focus)
		}
		if state, _ = play(state, keys("ctrl+w p")); state.Focus != Sidebar || state.Selected.Name != object.Name {
			t.Errorf("%q: the way back leads to %s, %+v", typed, state.Focus, state.Selected)
		}
	}
}

// Code written on Windows would show ^M at the end of every line.
func TestDefinitionsHaveOneKindOfLineEnd(t *testing.T) {
	_, effects := play(browsing(), append(keys("j s"), Inspected{ID: 1, Text: "a\r\nb\nc\rd"}))
	if want := (ShowDefinition{Name: "customers", Text: "a\nb\nc\rd"}); !slices.Contains(effects, Effect(want)) {
		t.Errorf("effects %#v", effects)
	}
}

func TestClosingADefinition(t *testing.T) {
	state, _ := play(browsing(), append(keys("j s"), Inspected{ID: 1, Text: "create it"}))
	back, _ := play(state, []Event{DefinitionClosed{}})
	if back.Focus != Sidebar || back.Selected.Name != "customers" {
		t.Errorf("back at %s, %+v", back.Focus, back.Selected)
	}
	// By then the user may have gone somewhere else.
	state, _ = play(state, append(keys("ctrl+w j"), DefinitionClosed{}))
	if state.Focus != Results {
		t.Errorf("pulled away to %s", state.Focus)
	}
}

// Grabbing the focus while the user has moved on would send keys astray.
func TestLateDefinitionsAreDropped(t *testing.T) {
	answer := Inspected{ID: 1, Text: "create it"}
	for _, typed := range []string{"j", "h", "ctrl+w l", "ctrl+w l ctrl+w h j", "s", "i", "G enter", "-", "X", "ctrl+w ?"} {
		state, _ := play(browsing(), keys("j s"))
		state, _ = play(state, keys(typed))
		focus := state.Focus
		after, effects := play(state, []Event{answer})
		if effects != nil || after.Focus != focus {
			t.Errorf("after %q: %#v, focus %s", typed, effects, after.Focus)
		}
		after, _ = play(state, []Event{InspectionFailed{ID: 1, Problem: "late"}})
		if after.Notice != state.Notice || Shown(after).Problem != "" {
			t.Errorf("after %q, a problem nobody asked for: %q", typed, after.Notice)
		}
	}
	// What there is to know is another question. Its answer doesn't move the focus.
	state, _ := play(browsing(), keys("j s i"))
	if state, _ = play(state, []Event{Inspected{ID: 2, About: indexed(2)}}); len(Shown(state).Result.Rows) != 2 || state.Focus != Sidebar {
		t.Errorf("about: %+v, focus %s", Shown(state), state.Focus)
	}
}

func TestDefinitionProblems(t *testing.T) {
	state, _ := play(browsing(), append(keys("j s"), InspectionFailed{ID: 1, Problem: "denied"}))
	if !strings.Contains(state.Notice, "customers") || !strings.Contains(state.Notice, "denied") || state.Focus != Sidebar {
		t.Errorf("notice %q, focus %s", state.Notice, state.Focus)
	}
	crashed, _ := play(browsing(), []Event{EditorExited{Problem: "crash"}})
	state, effects := play(crashed, keys("j s"))
	if effects != nil || !strings.Contains(state.Notice, "Neovim") {
		t.Errorf("without Neovim: %#v, notice %q", effects, state.Notice)
	}
	// It may also end while we wait.
	state, _ = play(browsing(), append(keys("j s"), EditorExited{Problem: "crash"}))
	if _, effects = play(state, []Event{Inspected{ID: 1, Text: "x"}}); effects != nil {
		t.Errorf("Neovim is gone: %#v", effects)
	}
}

func TestReadingContext(t *testing.T) {
	state, _ := play(connected(), []Event{EditorReading{Reading: true}})
	if KeyContext(state) != keymap.Reading {
		t.Errorf("context %s", KeyContext(state))
	}
	for typed, want := range map[string]string{"q": "q", "enter": "<CR>", "ctrl+w v": "<C-w>v"} {
		if _, effects := play(state, keys(typed)); !reflect.DeepEqual(effects, []Effect{SendKeys{Keys: want}}) {
			t.Errorf("%q: %#v", typed, effects)
		}
	}
	if moved, _ := play(state, keys("ctrl+w h")); moved.Focus != Sidebar {
		t.Error("no way out")
	}
	if state, _ = play(state, []Event{EditorReading{}}); KeyContext(state) != keymap.Query {
		t.Errorf("context %s after closing", KeyContext(state))
	}
	state, _ = play(state, []Event{EditorReading{Reading: true}, EditorExited{Problem: "crash"}})
	if state, _ = play(state, keys("enter")); state.Editor.Reading {
		t.Error("a new Neovim starts out reading")
	}
}

// On a narrow terminal the sidebar covers the results.
func TestInspectingOnANarrowTerminal(t *testing.T) {
	for _, prepare := range [][]Event{{Resized{Width: 50, Height: 20}}, keys("ctrl+w o")} {
		state, _ := play(browsing(), prepare)
		state, _ = play(state, keys("j i"))
		if _, visible := insideOf(state, Results); !visible {
			t.Errorf("after %#v the answer is out of sight, focus %s", prepare, state.Focus)
		}
	}
}

// related is what there is to know about the orders.
func related() db.About {
	table := func(namespace, name string) db.Object {
		return db.Object{Namespace: namespace, Kind: db.BaseTable, Name: name}
	}
	return db.About{
		Indexes:    []db.Index{{Name: "PRIMARY", Columns: []string{"id"}, Details: []string{"unique", "btree"}}, {Name: "by_a", Columns: []string{"a desc", "b"}}},
		RefersTo:   []db.Reference{{Name: "fk", Other: table("shop", "customers"), From: []string{"c1", "c2"}, To: []string{"id", "part"}, Details: []string{"on delete cascade"}}, {Other: table("mysql", "user"), From: []string{"u"}, To: []string{"Host"}}},
		ReferredBy: []db.Reference{{Name: "self", Other: table("shop", "orders"), From: []string{"parent"}, To: []string{"id"}}, {Other: table("shop", "unlisted"), From: []string{"o"}, To: []string{"id"}}},
		Triggers:   []db.TableTrigger{{Object: db.Object{Namespace: "shop", Kind: db.Trigger, Name: "stamp"}, When: "before insert"}},
	}
}

// inOrders has asked about the orders, and is in the pane with the answer.
func inOrders() State {
	state, _ := play(browsing(), append(keys("j j I"), Inspected{ID: 1, About: related()}))
	return state
}

func TestAboutATable(t *testing.T) {
	var lines []string
	for _, row := range Shown(inOrders()).Result.Rows {
		var cells []string
		for _, value := range row {
			cells = append(cells, value.Text)
		}
		lines = append(lines, strings.Join(cells, "|"))
	}
	want := []string{
		"index|PRIMARY|id|unique, btree", "index|by_a|a desc, b|",
		"refers to|customers|c1, c2 → id, part|on delete cascade, fk", "refers to|mysql.user|u → Host|",
		"referred to by|orders|parent → id|self", "referred to by|unlisted|o → id|",
		"trigger|stamp||before insert",
	}
	if !slices.Equal(lines, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	empty, _ := play(browsing(), append(keys("j i"), Inspected{ID: 1}))
	if shown := Shown(empty); shown.Status != Succeeded || len(shown.Result.Rows) != 0 {
		t.Errorf("nothing to tell: %+v", shown)
	}
}

func TestFollowingARelation(t *testing.T) {
	for typed, want := range map[string]db.Object{
		"g g j j enter":     customers,
		"g g j j j enter":   {Namespace: "mysql", Kind: db.BaseTable, Name: "user"},
		"g g j j j j enter": {Namespace: "shop", Kind: db.BaseTable, Name: "orders"},
	} {
		// Whatever is closed has to open, or the selection would be out of sight.
		closed := inOrders()
		closed.Opened = map[Node]bool{{Namespace: "shop", Group: "Tables"}: false}
		state, effects := play(closed, keys(typed))
		if got := only[Inspect](effects); len(got) != 1 || got[0] != (Inspect{ID: 2, Connection: 1, Object: want, Aspect: About}) {
			t.Errorf("%q asks %+v", typed, got)
		}
		if state.Selected != (Node{Namespace: want.Namespace, Group: "Tables", Name: want.Name}) || state.Focus != Results || Shown(state).Status != Running {
			t.Errorf("%q: selected %+v, focus %s", typed, state.Selected, state.Focus)
		}
		if late, _ := play(state, []Event{Inspected{ID: 1, About: related()}}); Shown(late).Status != Running {
			t.Errorf("%q: a late answer counts", typed)
		}
		// Before and after the answer, one step leads back to the same row, and the next
		// one out.
		answer := Inspected{ID: 2, About: related()}
		there, _ := play(state, []Event{answer})
		from, _ := play(closed, keys(strings.TrimSuffix(typed, " enter")))
		for _, state := range []State{state, there} {
			for _, key := range []string{"esc", "q", "ctrl+o"} {
				back, effects := play(state, keys(key))
				if len(only[Inspect](effects)) > 0 || back.Focus != Results || back.Selected != from.Selected || !reflect.DeepEqual(back.Detail, from.Detail) {
					t.Errorf("%q: %s leads to %s, %+v", typed, key, back.Focus, back.Selected)
				}
				if late, _ := play(back, []Event{answer}); !reflect.DeepEqual(late.Detail, from.Detail) || late.Focus != Results {
					t.Errorf("%q: after %s a late answer counts", typed, key)
				}
				if out, _ := play(back, keys(key)); out.Focus != Sidebar || out.Detail.Open {
					t.Errorf("%q: the second %s leads to %s", typed, key, out.Focus)
				}
			}
		}
	}
	// One that the sidebar doesn't list still has something to show.
	state, effects := play(inOrders(), keys("G k enter"))
	if got := only[Inspect](effects); len(got) != 1 || got[0].Object.Name != "unlisted" || !state.Detail.Open {
		t.Errorf("unlisted: %v", effects)
	}
	// An index leads nowhere, so enter shows all of the row, as elsewhere.
	if state, effects = play(inOrders(), keys("g g enter")); !InRecord(state) || len(effects) > 0 {
		t.Errorf("an index: %v", effects)
	}
	dropped := inOrders()
	dropped.Connection.Status = Dropped
	if state, effects = play(dropped, keys("g g j j enter")); len(only[Inspect](effects)) > 0 || !state.Connection.Reopening || state.Selected != dropped.Selected {
		t.Errorf("without a connection: %v", effects)
	}
}

// Every step has its way back, also after others were taken back, looked at a trigger
// or never got an answer.
func TestEveryStepLeadsBack(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 6)) //nolint:gosec // only makes steps
	for range 300 {
		state := inOrders()
		trail := []State{state}
		for range 30 {
			here := trail[len(trail)-1]
			switch link := 2 + random.IntN(5); {
			case random.IntN(3) == 0 && len(trail) > 1:
				state, _ = play(state, keys("esc"))
				trail = trail[:len(trail)-1]
				here = trail[len(trail)-1]
				if state.Selected != here.Selected || !reflect.DeepEqual(state.Detail, here.Detail) || state.Focus != Results {
					t.Fatalf("back at %+v, want %+v", state.Selected, here.Selected)
				}
			case Shown(state).Status != Succeeded: // only back from here
			case link == 6:
				state, _ = play(state, keys("G enter"))
				state, _ = play(state, []Event{Inspected{ID: state.Asked.ID, Text: "create trigger"}, DefinitionClosed{}})
				trail[len(trail)-1] = state
			default:
				state, _ = play(state, keys("g g"+strings.Repeat(" j", link)))
				trail[len(trail)-1] = state
				state, _ = play(state, keys("enter"))
				if state.Asked.ID <= here.Asked.ID {
					t.Fatalf("question %d again", state.Asked.ID)
				}
				if random.IntN(4) > 0 {
					state, _ = play(state, []Event{Inspected{ID: state.Asked.ID, About: related()}})
				}
				trail = append(trail, state)
			}
		}
		for range trail {
			state, _ = play(state, keys("esc"))
		}
		if state.Focus != Sidebar || state.Detail.Open {
			t.Fatalf("%d steps back lead to %s", len(trail), state.Focus)
		}
	}
	// A slow answer about a table that was left again is not about the next one.
	other, effects := play(inOrders(), keys("g g j j enter esc j enter"))
	if got := only[Inspect](effects); len(got) != 2 || got[0].ID == got[1].ID {
		t.Fatalf("asked %+v", got)
	}
	if late, _ := play(other, []Event{Inspected{ID: 2, About: related()}}); Shown(late).Status != Running {
		t.Error("the answer about another table counts")
	}
	// Nor is it the definition that was asked for before that.
	back, _ := play(inOrders(), keys("G enter g g j j enter esc G"))
	if late, effects := play(back, []Event{Inspected{ID: 3, About: related()}}); late.Focus != Results || len(only[ShowDefinition](effects)) > 0 {
		t.Errorf("the answer about a table opens a definition: %v", effects)
	}
	// What i shows next begins a trail of its own.
	followed, _ := play(inOrders(), append(keys("g g j j enter"), Inspected{ID: 2, About: related()}))
	followed, _ = play(followed, append(keys("ctrl+w h i"), Inspected{ID: 3, About: related()}))
	if out, _ := play(followed, keys("ctrl+w j esc")); out.Detail.Open {
		t.Error("i keeps the trail of another table")
	}
}

func TestFollowingATrigger(t *testing.T) {
	asked, effects := play(inOrders(), keys("G enter"))
	stamp := db.Object{Namespace: "shop", Kind: db.Trigger, Name: "stamp"}
	if got := only[Inspect](effects); len(got) != 1 || got[0] != (Inspect{ID: 2, Connection: 1, Object: stamp, Aspect: Definition}) {
		t.Fatalf("%v", effects)
	}
	answer := Inspected{ID: 2, Text: "create trigger"}
	shown, effects := play(asked, []Event{answer})
	if got := only[ShowDefinition](effects); len(got) != 1 || got[0].Name != "stamp" || shown.Focus != Query {
		t.Fatalf("%v, focus %s", effects, shown.Focus)
	}
	if back, _ := play(shown, []Event{DefinitionClosed{}}); back.Focus != Results || Shown(back).Row != 6 {
		t.Errorf("closing leads to %s, row %d", back.Focus, Shown(back).Row)
	}
	// Meanwhile the user may have moved on, and must keep the focus.
	for _, typed := range []string{"k", "esc", "ctrl+w k", "k enter", "ctrl+w ?", "/"} {
		moved, _ := play(asked, keys(typed))
		if after, effects := play(moved, []Event{answer}); len(only[ShowDefinition](effects)) > 0 || after.Focus != moved.Focus {
			t.Errorf("after %q: %v", typed, effects)
		}
	}
	// The pane it came from may be gone by the time it closes.
	gone := shown
	gone.Detail.Open, gone.ResultsHidden = false, true
	if back, _ := play(gone, []Event{DefinitionClosed{}}); back.Focus != Sidebar {
		t.Errorf("without that pane: %s", back.Focus)
	}
}

// I goes to its answer, and esc back to the table, whatever was there before.
func TestAboutTakesTheFocus(t *testing.T) {
	ran, _ := play(browsing(), []Event{request})
	ran, _ = play(ran, []Event{QueryFinished{ID: 1, Result: table(3, 1)}})
	for name, before := range map[string]State{"no result": browsing(), "a result": ran} {
		before.Focus = Sidebar
		before, _ = play(before, keys("j"))
		asked, _ := play(before, keys("I"))
		if asked.Focus != Results || asked.Selected != before.Selected {
			t.Errorf("%s: I leads to %s", name, asked.Focus)
		}
		shown, _ := play(asked, []Event{Inspected{ID: 1, About: related()}})
		for wait, state := range map[string]State{"answered": shown, "waiting": asked} {
			back, _ := play(state, keys("esc"))
			if back.Focus != Sidebar || back.Detail.Open || back.Selected != before.Selected || back.ResultsHidden != before.ResultsHidden {
				t.Errorf("%s, %s: esc leads to %s, hidden %v", name, wait, back.Focus, back.ResultsHidden)
			}
		}
		if other, _ := play(shown, keys("ctrl+w p")); other.Focus != Sidebar {
			t.Errorf("%s: ctrl+w p leads to %s", name, other.Focus)
		}
		// Following a relation is a step within the pane.
		followed, _ := play(shown, append(keys("g g j j enter"), Inspected{ID: 2, About: related()}))
		if other, _ := play(followed, keys("ctrl+w p")); followed.Focus != Results || other.Focus != Sidebar {
			t.Errorf("%s: after following, %s and then %s", name, followed.Focus, other.Focus)
		}
	}
	// An answer must not call back someone who has left.
	left, _ := play(browsing(), append(keys("j I ctrl+w k"), Inspected{ID: 1, About: related()}))
	if left.Focus == Results {
		t.Error("the answer takes the focus")
	}
}

// i stays, so that one table after the other is only j and i.
func TestSkimmingTables(t *testing.T) {
	state := browsing()
	for i, name := range []string{"customers", "orders"} {
		state, _ = play(state, append(keys("j i"), Inspected{ID: i + 1, About: related()}))
		if state.Focus != Sidebar || state.Selected.Name != name || state.Detail.Title != name+"  about" || Shown(state).Status != Succeeded {
			t.Fatalf("focus %s, selected %+v, shown %s", state.Focus, state.Selected, state.Detail.Title)
		}
	}
	// What is there already needs no second question.
	inside, effects := play(state, keys("I"))
	if len(only[Inspect](effects)) > 0 || inside.Focus != Results || !reflect.DeepEqual(inside.Detail, state.Detail) {
		t.Errorf("I asks %v, focus %s", effects, inside.Focus)
	}
	if back, _ := play(inside, keys("esc")); back.Focus != Sidebar || back.Detail.Open {
		t.Errorf("esc leads to %s", back.Focus)
	}
	// That doesn't hold for another table, or after a failure.
	if _, effects = play(state, keys("k I")); len(only[Inspect](effects)) != 1 {
		t.Errorf("another table: %v", effects)
	}
	// Nor if the last question was how that other table was created.
	if _, effects = play(state, keys("k s I")); len(only[Inspect](effects)) != 2 {
		t.Errorf("after s on another table: %v", effects)
	}
	failed, _ := play(state, append(keys("i"), InspectionFailed{ID: 3, Problem: "denied"}))
	if again, effects := play(failed, keys("I")); len(only[Inspect](effects)) != 1 || again.Focus != Results {
		t.Errorf("after a failure: %v, focus %s", effects, again.Focus)
	}
	// A list that has covered it is something else.
	state.Profiles = slices.Clone(state.Profiles)
	state.Profiles[0].History, state.HistoryDir = true, "/history"
	covered, _ := play(state, keys("g l ctrl+w h"))
	if covered.Detail.List == "" || covered.Focus != Sidebar {
		t.Fatalf("no list: %+v, focus %s", covered.Detail, covered.Focus)
	}
	if again, effects := play(covered, keys("I")); len(only[Inspect](effects)) != 1 || again.Detail.List != "" {
		t.Errorf("below a list: %v", effects)
	}
}
