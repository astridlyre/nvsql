package app

import (
	"reflect"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
)

const (
	bothConnections = "local <\na/b"
	storeTree       = "Tables 2 <\n  customers\n  orders\nViews 1\nProcedures 1\nEvents 1\nOther databases 2"
)

// The list is there for choosing. In a database only that matters.
func TestTheSidebarShowsOneOrTheOther(t *testing.T) {
	gone := ConnectionChecked{ID: 1, Problem: "gone"}
	for _, tt := range []struct {
		name   string
		start  State
		events []Event
		want   string
	}{
		{"at first", atQuery(connected().Profiles...), nil, bothConnections},
		{"connecting", atQuery(connected().Profiles...), keys("ctrl+w h enter"), bothConnections},
		{"refused", atQuery(connected().Profiles...), append(keys("ctrl+w h enter"), ConnectionRefused{ID: 1, Problem: "no"}), bothConnections},
		{"stopped", atQuery(connected().Profiles...), keys("ctrl+w h enter ctrl+c"), bothConnections},
		{"connected, without the names yet", connected(), nil, ""},
		{"with them", browsing(), nil, storeTree},
		{"dropped", browsing(), []Event{gone}, storeTree},
		{"connecting again", browsing(), append([]Event{gone}, keys("ctrl+l")...), storeTree},
		{"that failed", browsing(), append(append([]Event{gone}, keys("ctrl+l")...), ConnectionRefused{ID: 2, Problem: "no"}), storeTree},
	} {
		if state, _ := play(tt.start, tt.events); outline(state) != tt.want {
			t.Errorf("%s, got:\n%s\nwant:\n%s", tt.name, outline(state), tt.want)
		}
	}
	// The selection of the list doesn't count for the tree: here the user moved on
	// to another connection before the first one answered.
	state, _ := play(atQuery(connected().Profiles...), append(keys("ctrl+w h enter j"), ConnectionOpened{ID: 1}, SchemaLoaded{Connection: 1, Schema: store}))
	if outline(state) != storeTree {
		t.Errorf("after moving on, got:\n%s", outline(state))
	}
}

func TestSwitchingConnections(t *testing.T) {
	before, _ := play(browsing(), keys("j l j"))
	offered, effects := play(before, keys("-"))
	if len(effects) > 0 || outline(offered) != bothConnections || KeyContext(offered) != keymap.Switching || offered.Connection.Status != Connected {
		t.Fatalf("effects %#v, %s, got:\n%s", effects, KeyContext(offered), outline(offered))
	}
	// Every way back leads to the same line, and touches nothing.
	for _, typed := range []string{"esc", "q", "ctrl+o", "-", "enter", "j esc", "j k enter", "/ a esc esc", "ctrl+w l ctrl+w h", "j ctrl+w l ctrl+w h", "ctrl+w q ctrl+w h"} {
		if state, effects := play(offered, keys(typed)); len(leavers(effects)) > 0 || outline(state) != outline(before) || state.Connection.ID != 1 {
			t.Errorf("%q: effects %#v, got:\n%s", typed, effects, outline(state))
		}
	}
	// The line may be gone by then.
	state, _ := play(offered, append([]Event{SchemaLoaded{Connection: 1, Schema: db.Schema{Current: "shop", Tables: store.Tables[1:]}}}, keys("esc")...))
	if !strings.HasPrefix(outline(state), "Tables 1 <") {
		t.Errorf("a dropped table, got:\n%s", outline(state))
	}

	state, effects = play(offered, keys("j enter"))
	if got := leavers(effects); len(got) != 2 || got[0] != (CloseConnection{ID: 1}) || !reflect.DeepEqual(got[1], OpenConnection{ID: 2, Profile: state.Profiles[1]}) {
		t.Errorf("another one: %#v", got)
	}
	if state, _ = play(state, []Event{ConnectionOpened{ID: 2}, SchemaLoaded{Connection: 2, Schema: store}}); outline(state) != storeTree || state.Selected.Profile != 1 {
		t.Errorf("then, got:\n%s", outline(state))
	}
	// Enter on one that was lost is the wish to have it back.
	lost, _ := play(offered, []Event{ConnectionChecked{ID: 1, Problem: "gone"}})
	if state, effects = play(lost, keys("enter")); len(leavers(effects)) != 1 || !state.Connection.Reopening || outline(state) != outline(before) {
		t.Errorf("a lost one: %#v, got:\n%s", effects, outline(state))
	}
	// Without a connection there is nothing to switch from.
	if state, effects = play(inSidebar(), keys("- esc q")); len(effects) > 0 || KeyContext(state) != keymap.List {
		t.Errorf("without one: %s, %#v", KeyContext(state), effects)
	}
}

func TestDisconnecting(t *testing.T) {
	closed := []Effect{CloseConnection{ID: 1}}
	for name, tt := range map[string]struct {
		start State
		typed string
		want  []Effect
	}{
		"in the tree":          {browsing(), "j X", closed},
		"in the list":          {browsing(), "- X", closed},
		"at another one":       {browsing(), "- j X", closed},
		"while connecting":     {atQuery(connected().Profiles...), "ctrl+w h enter X", append([]Effect{OpenConnection{ID: 1, Profile: local}}, closed...)},
		"without a connection": {atQuery(connected().Profiles...), "ctrl+w h X", nil},
	} {
		state, effects := play(tt.start, keys(tt.typed))
		if got := leavers(effects); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %#v", name, got)
		}
		if state.Connection.Status != Disconnected || outline(state) != bothConnections || KeyContext(state) != keymap.List || len(state.Schema.Tables) > 0 {
			t.Errorf("%s: %+v, got:\n%s", name, state.Connection, outline(state))
		}
		// Late answers bring nothing back, and enter does.
		state, _ = play(state, []Event{SchemaLoaded{Connection: 1, Schema: store}, ConnectionChecked{ID: 1, Problem: "gone"}, CheckDue{ID: 1}})
		if state.Connection.Status != Disconnected || outline(state) != bothConnections || len(state.Schema.Tables) > 0 {
			t.Errorf("%s, a late answer: %+v", name, state.Connection)
		}
		if state, _ = play(state, keys("enter")); state.Connection.Status != Connecting {
			t.Errorf("%s: enter doesn't connect again: %+v", name, state.Connection)
		}
	}

	// It is as good as gone already, so there is nothing to close.
	lost, _ := play(browsing(), []Event{ConnectionChecked{ID: 1, Problem: "gone"}})
	if state, effects := play(lost, keys("X")); len(effects) > 0 || state.Connection.Status != Disconnected || state.Connection.Problem != "" || outline(state) != bothConnections {
		t.Errorf("a lost one: %#v, %+v", effects, state.Connection)
	}
	// Closing the session ends a plan, which then says that it lost its connection.
	planning := browsing()
	planning.Profiles[0].Syntax.Explained = []string{"select"}
	planning, _ = play(planning, append([]Event{wantPlan}, keys("X")...))
	if state, effects := play(planning, []Event{ExplainFailed{ID: 1, Problem: "gone", ConnectionLost: true}}); state.Connection.Status != Disconnected || len(effects) > 0 || state.Planning.Active {
		t.Errorf("a plan brings it back: %#v, %+v", effects, state.Connection)
	}
	// Until it does, it keeps nobody waiting.
	if state, _ := play(planning, []Event{request}); !strings.Contains(state.Notice, "Not connected") {
		t.Errorf("a query meanwhile: %q", state.Notice)
	}
	// A query ends with its connection, but its rows stay.
	running, _ := play(browsing(), append([]Event{request}, keys("X")...))
	if running.Run.Status != Cancelled {
		t.Errorf("a query: %s", running.Run.Status)
	}
	done, _ := play(browsing(), append([]Event{request, QueryFinished{ID: 1, Result: table(2, 2)}}, keys("ctrl+w h X")...))
	if len(done.Run.Result.Rows) != 2 || done.ResultsHidden {
		t.Errorf("the rows are gone: %+v", done.Run)
	}
	if state, effects := play(done, []Event{request}); len(effects) > 0 || !strings.Contains(state.Notice, "Not connected") {
		t.Errorf("a query without a connection: %#v, %q", effects, state.Notice)
	}
}

func TestDisconnectingInATransaction(t *testing.T) {
	asked, effects := play(changing(), keys("X"))
	if len(leavers(effects)) > 0 || asked.Confirmation.Leaving != Disconnecting || !InTransaction(asked) {
		t.Fatalf("asks %+v, %#v", asked.Confirmation, effects)
	}
	if state, effects := play(asked, keys("n")); len(leavers(effects)) > 0 || !InTransaction(state) || Asking(state) {
		t.Errorf("no: %#v", effects)
	}
	if state, effects := play(asked, keys("y")); !reflect.DeepEqual(leavers(effects), []Effect{CloseConnection{ID: 1}}) || state.Connection.Status != Disconnected || Asking(state) {
		t.Errorf("yes: %#v, %+v", effects, state.Connection)
	}
}
