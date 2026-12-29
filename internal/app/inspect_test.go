package app

import (
	"reflect"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
)

var customers = db.Table{Namespace: "shop", Name: "customers"}

func TestInspecting(t *testing.T) {
	ask := func(id int, table db.Table, aspect Aspect) []Effect {
		return []Effect{InspectTable{ID: id, Connection: 1, Table: table, Aspect: aspect}}
	}
	recent := db.Table{Namespace: "shop", Name: "recent", View: true}
	tests := []struct {
		name, typed, title string
		want               []Effect
	}{
		{"indexes", "j j i", "customers  indexes", ask(1, customers, Indexes)},
		{"definition", "j j s", "customers  create table", ask(1, customers, Definition)},
		{"from a column", "j j l j j i", "customers  indexes", ask(1, customers, Indexes)},
		{"a view", "j h j l j s", "recent  create view", ask(1, recent, Definition)},
		{"not a group", "j i s", "", nil},
		{"not a connection", "i s G i s", "", nil},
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
	asked, _ := play(browsing(), keys("j j i s"))
	if state, _ := play(asked, []Event{TableInspected{ID: 1, Text: "old"}}); Shown(state).Status != Running {
		t.Errorf("a late answer was taken: %+v", Shown(state))
	}
	state, _ := play(asked, []Event{TableInspected{ID: 2, Text: "create table"}})
	if Shown(state).Status != Succeeded || Shown(state).Text != "create table" {
		t.Errorf("shown %+v", Shown(state))
	}
	state, _ = play(asked, []Event{InspectionFailed{ID: 2, Problem: "denied"}})
	if Shown(state).Status != Failed || Shown(state).Problem != "denied" {
		t.Errorf("shown %+v", Shown(state))
	}
	state, _ = play(asked, append(keys("esc"), TableInspected{ID: 2, Text: "x"}))
	if state.Detail.Open || !state.ResultsHidden {
		t.Errorf("closed, but came back: %+v", state.Detail)
	}
	state, _ = play(asked, keys("G enter"))
	if state.Detail.Open {
		t.Error("still about a table of the old connection")
	}
}

// Looking at a table must not cost anyone a result that took long to get.
func TestDetailKeepsTheResult(t *testing.T) {
	state, _ := play(browsing(), []Event{request, QueryFinished{ID: 1, Result: table(50, 3)}})
	state, _ = play(state, keys("ctrl+w l ctrl+w j G l ctrl+w h"))
	before := state.Run
	state, _ = play(state, append(keys("j j i"), TableInspected{ID: 1, Result: table(9, 2)}))
	state, _ = play(state, keys("ctrl+w l ctrl+w j j j l"))
	if got := Shown(state); got.Row != 2 || got.Column != 1 || len(got.Result.Rows) != 9 {
		t.Errorf("in the detail: %d, %d of %d", got.Row, got.Column, len(got.Result.Rows))
	}
	state, _ = play(state, keys("esc"))
	if !reflect.DeepEqual(Shown(state), before) || state.Focus != Results || state.ResultsHidden {
		t.Errorf("came back as %+v, focus %s", Shown(state), state.Focus)
	}
}

func TestDetailAndQueries(t *testing.T) {
	// A query that is running goes on, can be cancelled, and shows afterwards.
	running, _ := play(browsing(), append([]Event{request}, keys("j j i ctrl+w l ctrl+w j")...))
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
	state, _ := play(browsing(), append(keys("j j i"), request))
	if state.Detail.Open {
		t.Error("the detail hides the new query")
	}
}

func TestClosingTheOnlyThingInTheDrawer(t *testing.T) {
	state, _ := play(browsing(), append(keys("j j i"), TableInspected{ID: 1, Result: table(1, 1)}))
	state, _ = play(state, keys("ctrl+w l ctrl+w j esc"))
	if !state.ResultsHidden || state.Focus == Results {
		t.Errorf("an empty drawer stays: focus %s", state.Focus)
	}
}

func TestReadingALongText(t *testing.T) {
	text := strings.Repeat("a line that goes on and on, much further than the pane is wide, so it has to be broken somewhere\n", 30)
	state, _ := play(browsing(), append(keys("j j s"), TableInspected{ID: 1, Text: text}))
	state, _ = play(state, keys("ctrl+w l ctrl+w j G"))
	run := Shown(state)
	if run.Row < 59 || run.Top == 0 || run.Row < run.Top {
		t.Errorf("at the end: row %d, top %d", run.Row, run.Top)
	}
	inside, _ := insideOf(state, Results)
	if run.Row != run.Top+inside.Height-1 {
		t.Errorf("the last line is at %d, height %d", run.Row-run.Top, inside.Height)
	}
	if state, _ = play(state, []Event{Resized{Width: 300, Height: 30}}); Shown(state).Row > 30 {
		t.Errorf("wider, but still at row %d", Shown(state).Row)
	}
}

// On a narrow terminal the sidebar covers the results.
func TestInspectingOnANarrowTerminal(t *testing.T) {
	for _, prepare := range [][]Event{{Resized{Width: 50, Height: 20}}, keys("ctrl+w o")} {
		state, _ := play(browsing(), prepare)
		state, _ = play(state, keys("j j i"))
		if _, visible := insideOf(state, Results); !visible {
			t.Errorf("after %#v the answer is out of sight, focus %s", prepare, state.Focus)
		}
	}
}
