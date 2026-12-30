package app

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/sqltext"
)

func number(text string) db.Value { return db.Value{Kind: db.Number, Text: text} }

// planner is connected to a database that can explain.
func planner() State {
	state := connected()
	state.Profiles[0].Syntax = sqltext.Syntax{
		Explained: []string{"select", "delete"}, Reading: map[string][]string{"select": nil, "show": nil},
	}
	return state
}

var (
	wantPlan = QueryRequested{Text: "select 1; select 2", Cursor: 12, For: ToExplain}
	steps    = []db.Step{
		{Text: "Sort", Cost: number("7")},
		{Depth: 1, Text: "Table scan on \x1b[31musers", Rows: number("1200"), Cost: number("3.5")},
	}
)

func TestExplaining(t *testing.T) {
	plan := func(id int) Explain { return Explain{ID: id, Connection: 1, Statement: "select 2"} }
	dropped, _ := play(planner(), []Event{ConnectionChecked{ID: 1, Problem: "gone"}})
	silent := planner()
	silent.Profiles[0].Syntax.Explained = nil
	waiting := []Event{wantPlan}
	then := func(events ...Event) []Event { return append(waiting[:1:1], events...) }
	relevant := []string{"Explain", "CancelExplain", "RunQuery", "OpenConnection", "CloseConnection", "CheckConnection"}
	tests := []struct {
		name       string
		start      State
		events     []Event
		want       []Effect
		wantStatus RunStatus // of what the results pane shows
		wantNotice string
	}{
		{name: "the statement under the cursor", events: waiting, want: []Effect{plan(1)}, wantStatus: Running},
		{name: "a selection", events: []Event{QueryRequested{Text: " select 3 ;\n", Selected: true, For: ToExplain}},
			want: []Effect{Explain{ID: 1, Connection: 1, Statement: "select 3"}}, wantStatus: Running},
		{name: "what changes something isn't asked about", events: []Event{QueryRequested{Text: "delete from t", For: ToExplain}},
			want: []Effect{Explain{ID: 1, Connection: 1, Statement: "delete from t"}}, wantStatus: Running},
		{name: "nothing there", events: []Event{QueryRequested{Text: "\n\nselect 1", For: ToExplain}}, wantNotice: "No statement here to explain"},
		{name: "a statement without a plan", events: []Event{QueryRequested{Text: "show tables", For: ToExplain}}, wantNotice: "SHOW has no plan"},
		{name: "a database without plans", start: silent, events: waiting, wantNotice: "can't explain"},
		{name: "not connected", start: atQuery(local), events: waiting, wantNotice: "Not connected"},

		{name: "the answer", events: then(Explained{ID: 1, Steps: steps}), want: []Effect{plan(1)}, wantStatus: Succeeded},
		{name: "a mistake", events: then(ExplainFailed{ID: 1, Problem: "no such table"}), want: []Effect{plan(1)}, wantStatus: Failed},
		{name: "a late answer", events: then(Explained{ID: 7, Steps: steps}), want: []Effect{plan(1)}, wantStatus: Running},
		{name: "one after another", events: then(Explained{ID: 1}, wantPlan), want: []Effect{plan(1), plan(2)}, wantStatus: Running},

		{name: "one at a time", events: then(wantPlan), want: []Effect{plan(1)}, wantStatus: Running, wantNotice: "still being made"},
		{name: "no query meanwhile", events: then(request), want: []Effect{plan(1)}, wantStatus: Running, wantNotice: "still being made"},
		{name: "not during a query", events: []Event{request, wantPlan},
			want: []Effect{RunQuery{ID: 1, Connection: 1, Statement: "select 2", Limit: queryLimit}}, wantStatus: Running, wantNotice: "still running"},
		{name: "no check meanwhile", events: then(SetupEnded{ID: 1}), want: []Effect{plan(1)}, wantStatus: Running},

		{name: "cancel", events: then(keys("ctrl+c")...), want: []Effect{plan(1), CancelExplain{ID: 1}}, wantStatus: Cancelling},
		{name: "cancel twice", events: then(keys("ctrl+c ctrl+c")...), want: []Effect{plan(1), CancelExplain{ID: 1}}, wantStatus: Cancelling},
		{name: "cancelled", events: then(append(keys("ctrl+c"), ExplainFailed{ID: 1, Cancelled: true})...),
			want: []Effect{plan(1), CancelExplain{ID: 1}}, wantStatus: Cancelled},
		{name: "too late to cancel", events: then(append(keys("ctrl+c"), Explained{ID: 1, Steps: steps})...),
			want: []Effect{plan(1), CancelExplain{ID: 1}}, wantStatus: Succeeded},
		{name: "closing it stops it", events: then(keys("ctrl+w j esc")...), want: []Effect{plan(1), CancelExplain{ID: 1}}},
		{name: "busy until it has stopped", events: then(append(keys("ctrl+w j esc ctrl+w l"), request)...),
			want: []Effect{plan(1), CancelExplain{ID: 1}}, wantNotice: "still being made"},
		{name: "free after that", events: then(append(keys("ctrl+w j esc"), ExplainFailed{ID: 1, Cancelled: true}, wantPlan)...),
			want: []Effect{plan(1), CancelExplain{ID: 1}, plan(2)}, wantStatus: Running},

		{name: "connect again first", start: dropped, events: append(waiting[:1:1], ConnectionOpened{ID: 2}),
			want:       []Effect{OpenConnection{ID: 2, Profile: dropped.Profiles[0]}, Explain{ID: 1, Connection: 2, Statement: "select 2"}},
			wantStatus: Running, wantNotice: "Reconnected"},
		{name: "the connection is lost", events: then(ExplainFailed{ID: 1, Problem: "gone", ConnectionLost: true}),
			want: []Effect{plan(1), CloseConnection{ID: 1}}, wantStatus: Failed, wantNotice: "Lost the connection"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.start.Profiles == nil {
				tt.start = planner()
			}
			state, all := play(tt.start, tt.events)
			var effects []Effect
			for _, effect := range all {
				if name := fmt.Sprintf("%T", effect); slices.Contains(relevant, strings.TrimPrefix(name, "app.")) {
					effects = append(effects, effect)
				}
			}
			if !reflect.DeepEqual(effects, tt.want) {
				t.Errorf("effects = %#v\nwant %#v", effects, tt.want)
			}
			if got := Shown(state).Status; got != tt.wantStatus {
				t.Errorf("status = %q, want %q", got, tt.wantStatus)
			}
			if !strings.Contains(state.Notice, tt.wantNotice) || tt.wantNotice == "" && state.Notice != "" {
				t.Errorf("notice = %q, want %q", state.Notice, tt.wantNotice)
			}
		})
	}
}

func TestPlanIsATable(t *testing.T) {
	state, _ := play(planner(), []Event{wantPlan, Explained{ID: 1, Steps: steps}})
	run := Shown(state)
	want := db.Result{Columns: []string{"rows", "cost", "step"}, Rows: [][]db.Value{
		{{}, number("7"), {Kind: db.Text, Text: "Sort"}},
		{number("1200"), number("3.5"), {Kind: db.Text, Text: "  Table scan on \x1b[31musers"}},
	}}
	if !reflect.DeepEqual(run.Result, want) {
		t.Errorf("got  %+v\nwant %+v", run.Result, want)
	}
	if state.Focus != Query || state.ResultsHidden || !state.Detail.Open {
		t.Errorf("focus %s, hidden %v, detail %+v", state.Focus, state.ResultsHidden, state.Detail)
	}
	// Not every database tells more than the steps.
	if got := planTable([]db.Step{{Text: "SCAN t"}}, planColumns); !reflect.DeepEqual(got.Columns, []string{"step"}) || len(got.Rows[0]) != 1 {
		t.Errorf("bare steps: %+v", got)
	}
	// Steps say more than fits in the usual column.
	long := strings.Repeat("x", 90)
	state, _ = play(planner(), []Event{wantPlan, Explained{ID: 1, Steps: []db.Step{{Text: long}}}})
	if run := Shown(state); len(run.Widths) != 1 || run.Widths[0] != 90 || run.Widest < 90 {
		t.Errorf("widths %v, at most %d", run.Widths, run.Widest)
	}
}

// The plan covers the last result. Closing it brings that back.
func TestPlanCoversTheResult(t *testing.T) {
	ran := []Event{request, QueryFinished{ID: 1, Result: table(3, 1)}, wantPlan, Explained{ID: 1, Steps: steps}}
	state, _ := play(planner(), ran)
	if len(Shown(state).Result.Rows) != 2 || len(state.Run.Result.Rows) != 3 {
		t.Fatalf("shown %+v", Shown(state))
	}
	state, _ = play(state, keys("ctrl+w j esc"))
	if state.Detail.Open || len(Shown(state).Result.Rows) != 3 || state.Focus != Results {
		t.Errorf("after esc: focus %s, shown %+v", state.Focus, Shown(state))
	}
	// Without one, the pane goes and the focus returns to the statement.
	state, _ = play(planner(), append(ran[2:4:4], keys("ctrl+w j esc")...))
	if state.Focus != Query || !state.ResultsHidden {
		t.Errorf("focus %s, hidden %v", state.Focus, state.ResultsHidden)
	}
}

// The answer may come when the user is already elsewhere.
func TestPlanLosesAnOldConnection(t *testing.T) {
	state := browsing()
	state.Profiles[state.Connection.Profile].Syntax.Explained = []string{"select"}
	state, _ = play(state, append([]Event{wantPlan}, keys("- j enter")...))
	before := state.Connection
	state, effects := play(state, []Event{ExplainFailed{ID: 1, Problem: "gone", ConnectionLost: true}})
	if before.ID != 2 || !reflect.DeepEqual(state.Connection, before) || len(effects) > 0 || state.Planning.Active {
		t.Errorf("connection %+v, was %+v; effects %+v", state.Connection, before, effects)
	}
}

// The next question about a table takes the place of the plan, which stops.
func TestInspectingInsteadOfAPlan(t *testing.T) {
	state := browsing()
	state.Profiles[state.Connection.Profile].Syntax.Explained = []string{"select"}
	state, effects := play(state, append([]Event{wantPlan}, keys("j i")...))
	cancelled := false
	for _, effect := range effects {
		cancelled = cancelled || reflect.DeepEqual(effect, CancelExplain{ID: 1})
	}
	if !cancelled || state.Detail.Title != "customers  about" {
		t.Errorf("cancelled %v, detail %+v", cancelled, state.Detail)
	}
	state, _ = play(state, []Event{Explained{ID: 1, Steps: steps}})
	if Shown(state).Status != Running || state.Planning.Active {
		t.Errorf("the plan took the place of the indexes: %+v", Shown(state))
	}
}

// Neovim must get every g at once: the next key may belong to f or r.
func TestLettersAreNotHeldBack(t *testing.T) {
	for _, typed := range []string{"f g", "g K", "g g", "r g K"} {
		state, effects := play(connected(), keys(typed))
		var sent []Effect
		for _, key := range strings.Fields(typed) {
			sent = append(sent, SendKeys{Keys: key})
		}
		if !reflect.DeepEqual(effects, sent) || state.PendingKeys != "" {
			t.Errorf("%s: %+v, pending %q", typed, effects, state.PendingKeys)
		}
	}
	// Neovim acts on these itself.
	for reading, key := range map[bool]string{false: "enter", true: "q"} {
		_, effects := play(connected(), append([]Event{EditorReading{Reading: reading}}, keys(key)...))
		if len(effects) != 1 || reflect.TypeOf(effects[0]) != reflect.TypeOf(SendKeys{}) {
			t.Errorf("%s: %+v", key, effects)
		}
	}
	hints := keymap.Hints(keymap.Default, keymap.Query)
	if len(hints) < 2 || hints[1] != (keymap.Entry{Keys: "g K", Help: "explain"}) {
		t.Errorf("hints: %+v", hints)
	}
}

// g Enter runs the statement, so it needs more care.
func TestMeasuring(t *testing.T) {
	measuring := func(change func(*State)) State {
		state := planner()
		state.Profiles[0].Syntax.Explained = []string{"select", "with", "delete"}
		state.Profiles[0].Syntax.Measured = []string{"select", "with"}
		if change != nil {
			change(&state)
		}
		return state
	}
	ask := func(text string) Event { return QueryRequested{Text: text, For: ToMeasure} }
	dropped, _ := play(measuring(nil), []Event{ConnectionChecked{ID: 1, Problem: "gone"}})
	want := Explain{ID: 1, Connection: 1, Statement: "select 1", Measure: true}
	again := want
	again.Connection = 2
	for _, tt := range []struct {
		name   string
		start  State
		events []Event
		want   []Effect
		notice string
	}{
		{"a query", measuring(nil), []Event{ask("select 1")}, []Effect{want}, ""},
		{"a change", measuring(nil), []Event{ask("delete from t")}, nil, "may change something. g K shows its plan"},
		{"a change, though nobody wants to be asked", measuring(func(s *State) { s.PromptForMutations = false }), []Event{ask("delete from t")}, nil, "may change something"},
		{"a change in disguise", measuring(nil), []Event{ask("with x as (select 1) delete from t")}, nil, "may change something"},
		{"someone's function", measuring(nil), []Event{ask("select tidy_up() from t")}, nil, "Not run: it calls tidy_up(), which may change something. g K shows its plan"},
		{"someone's function, but nothing can change", measuring(func(s *State) { s.Profiles[0].Syntax.MeasuresSafely = true }), []Event{ask("select f()")},
			[]Effect{Explain{ID: 1, Connection: 1, Statement: "select f()", Measure: true}}, ""},
		{"no plan at all", measuring(nil), []Event{ask("show tables")}, nil, "SHOW has no plan"},
		{"a database that can't", planner(), []Event{ask("select 1")}, nil, "can't measure"},
		{"one at a time", measuring(nil), []Event{ask("select 1"), ask("select 1")}, []Effect{want}, "still being made"},
		{"cancelled", measuring(nil), append([]Event{ask("select 1")}, keys("ctrl+c")...), []Effect{want, CancelExplain{ID: 1}}, ""},
		{"after connecting again", dropped, []Event{ask("select 1"), ConnectionOpened{ID: 2}}, []Effect{again}, "Reconnected"},
	} {
		state, effects := play(tt.start, tt.events)
		effects = slices.DeleteFunc(effects, func(e Effect) bool {
			return !slices.Contains([]string{"app.Explain", "app.CancelExplain", "app.RunQuery"}, fmt.Sprintf("%T", e))
		})
		if len(effects) != len(tt.want) || len(effects) > 0 && !reflect.DeepEqual(effects, tt.want) {
			t.Errorf("%s: %+v\nwant %+v", tt.name, effects, tt.want)
		}
		if !strings.Contains(state.Notice, tt.notice) || tt.notice == "" && state.Notice != "" {
			t.Errorf("%s: notice %q, want %q", tt.name, state.Notice, tt.notice)
		}
	}
}

func TestMeasuredPlanIsATable(t *testing.T) {
	state := planner()
	state.Profiles[0].Syntax.Measured = []string{"select"}
	scan := db.Step{Text: "Scan", Rows: number("3"), Cost: number("1.5"), Measured: db.Measured{Rows: number("900"), Loops: number("2"), Millis: number("1.250")}}
	never := db.Step{Depth: 1, Text: "Lookup", Rows: number("1"), Measured: db.Measured{Loops: number("0")}}
	state, _ = play(state, []Event{QueryRequested{Text: "select 1", For: ToMeasure}, Explained{ID: 1, Steps: []db.Step{scan, never}, Took: 3 * time.Second}})
	run := Shown(state)
	want := db.Result{Columns: []string{"expected", "rows", "loops", "ms", "note", "step"}, Rows: [][]db.Value{
		{number("3"), number("900"), number("2"), number("1.250"), {Kind: db.Text, Text: "expected 300× too few"}, {Kind: db.Text, Text: "Scan"}},
		{number("1"), {}, number("0"), {}, {}, {Kind: db.Text, Text: "  Lookup"}},
	}}
	if !reflect.DeepEqual(run.Result, want) || run.Took != 3*time.Second || state.Detail.Title != "plan  measured" {
		t.Errorf("%q, %v\ngot  %+v\nwant %+v", state.Detail.Title, run.Took, run.Result, want)
	}
}

// Whatever the user does, a session gets one thing to do at a time, and is free
// once all is answered.
func TestOneThingAtATime(t *testing.T) {
	type task struct{ id, connection int }
	random := rand.New(rand.NewPCG(5, 6)) //nolint:gosec // only picks what to do
	typed := strings.Fields("esc ctrl+c i s enter j k G h l ctrl+l")
	places := []string{"ctrl+w h", "ctrl+w j", "ctrl+w l", "ctrl+w p", "ctrl+w q", "g g"}
	for round := range 400 {
		state := browsing()
		for i := range state.Profiles {
			state.Profiles[i].Syntax = planner().Profiles[0].Syntax
			state.Profiles[i].Syntax.Measured = []string{"select"}
			state.Profiles[i].AutoReconnect = random.IntN(2) == 0
		}
		plans, queries := []task{}, []task{}
		var history []string
		do := func(events ...Event) {
			t.Helper()
			for _, event := range events {
				var effects []Effect
				state, effects = Update(state, event)
				history = append(history, fmt.Sprintf("%#v", event))
				for _, effect := range effects {
					var next task
					switch e := effect.(type) { //nolint:gochecksumtype // the others don't use the session
					case Explain:
						next = task{e.ID, e.Connection}
						plans = append(plans, next)
					case RunQuery:
						next = task{e.ID, e.Connection}
						queries = append(queries, next)
					default:
						continue
					}
					same := 0
					for _, other := range slices.Concat(plans, queries) {
						if other.connection == next.connection {
							same++
						}
					}
					if same > 1 {
						t.Fatalf("round %d: %d at once\n%s", round, same, strings.Join(history, "\n"))
					}
				}
			}
		}
		answer := func(lost bool) {
			if len(plans) > 0 {
				id := plans[0].id
				plans = plans[1:]
				do([]Event{Explained{ID: id, Steps: steps}, ExplainFailed{ID: id, Cancelled: true}, ExplainFailed{ID: id, Problem: "x", ConnectionLost: lost}}[random.IntN(3)])
			}
			if len(queries) > 0 {
				id := queries[0].id
				queries = queries[1:]
				do(QueryFinished{ID: id, Result: table(2, 1)})
			}
		}
		for range 40 {
			switch random.IntN(9) {
			case 0, 1:
				do([]Event{wantPlan, QueryRequested{Text: "select 1", For: ToMeasure}}[random.IntN(2)])
			case 2:
				do(request)
			case 3:
				answer(random.IntN(3) == 0)
			case 4:
				do(keys(places[random.IntN(len(places))])...)
			case 5:
				do(ConnectionOpened{ID: state.Connection.ID})
			default:
				do(keys(typed[random.IntN(len(typed))])...)
			}
		}
		for len(plans)+len(queries) > 0 {
			answer(false)
		}
		if state.Planning.Active || state.Run.active() || state.Detail.Title == "plan  estimates" && state.Detail.Run.active() {
			t.Fatalf("round %d: still busy: %+v, %+v\n%s", round, state.Planning, state.Detail, strings.Join(history, "\n"))
		}
	}
}
