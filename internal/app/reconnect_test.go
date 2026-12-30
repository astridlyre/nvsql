package app

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// update is Update with every effect but the ticks of the loader.
func update(state State, events ...Event) (State, []Effect) {
	var all []Effect
	for _, event := range events {
		var effects []Effect
		state, effects = Update(state, event)
		all = append(all, slicesWithout[ResizeEditor](slicesWithout[Tick](effects))...)
	}
	return state, all
}

func steady(auto bool) State {
	state := careful()
	state.PromptForMutations = false
	state.Profiles[0].AutoReconnect = auto
	return state
}

func reads(text string) QueryRequested { return QueryRequested{Text: text, Selected: true, For: ToRun} }

func opening(state State) OpenConnection {
	return OpenConnection{ID: state.Connection.ID, Profile: currentProfile(state)}
}

func TestIdleConnectionsAreChecked(t *testing.T) {
	state := steady(false)
	state, effects := update(state, CheckDue{ID: 1})
	if want := []Effect{CheckConnection{ID: 1}, Later{heartbeat, CheckDue{ID: 1}}}; !reflect.DeepEqual(effects, want) {
		t.Errorf("%#v", effects)
	}
	if after, effects := update(state, ConnectionChecked{ID: 1}); effects != nil || after.Connection.Status != Connected || after.Notice != "" {
		t.Errorf("it works: %#v", effects)
	}
	if _, effects := update(state, SetupEnded{ID: 1}); !reflect.DeepEqual(effects, []Effect{CheckConnection{ID: 1}}) {
		t.Errorf("the setup command ended: %#v", effects)
	}
	// A query notices by itself, and so does an export.
	busy, _ := update(state, reads("select 1"))
	if _, effects := update(busy, CheckDue{ID: 1}, SetupEnded{ID: 1}); !reflect.DeepEqual(effects, []Effect{Later{heartbeat, CheckDue{ID: 1}}}) {
		t.Errorf("during a query: %#v", effects)
	}
	if after, _ := update(busy, ConnectionChecked{ID: 1, Problem: "gone"}); after.Connection.Status != Connected || !after.Run.active() {
		t.Error("the check beats the query, which has more to tell")
	}
	// The chain ends with its connection, or there would be two of them.
	for _, event := range []Event{CheckDue{ID: 7}, SetupEnded{ID: 7}, ConnectionChecked{ID: 7, Problem: "gone"}, RetryDue{ID: 1}} {
		if after, effects := update(state, event); effects != nil || after.Connection != state.Connection {
			t.Errorf("late %#v: %#v", event, effects)
		}
	}
}

func TestADropWithoutAutoReconnect(t *testing.T) {
	for name, events := range map[string][]Event{
		"found idle":  {ConnectionChecked{ID: 1, Problem: "gone"}},
		"by a query":  {reads("select 1"), QueryFailed{ID: 1, Problem: "gone", ConnectionLost: true}},
		"by a delete": {reads("delete 1"), QueryFailed{ID: 1, Problem: "gone", ConnectionLost: true}},
	} {
		state, effects := update(steady(false), events...)
		if last := effects[len(effects)-1]; last != (CloseConnection{ID: 1}) || state.Connection.Status != Dropped || state.Connection.Problem != "gone" || !strings.Contains(state.Notice, "next query") {
			t.Errorf("%s: %#v, %+v, %q", name, last, state.Connection, state.Notice)
		}
		if _, effects := update(state, CheckDue{ID: 1}, ConnectionChecked{ID: 1, Problem: "gone"}, RetryDue{ID: 1}); effects != nil {
			t.Errorf("%s: goes on by itself: %#v", name, effects)
		}
	}
}

func TestTheNextQueryReconnects(t *testing.T) {
	dropped, _ := update(steady(false), ConnectionChecked{ID: 1, Problem: "gone"})
	state, effects := update(dropped, reads("select 1"))
	if !reflect.DeepEqual(effects, []Effect{opening(state)}) || state.Connection.ID != 2 || state.Connection.Status != Connecting {
		t.Fatalf("%#v", effects)
	}
	// Impatience replaces the statement.
	state, effects = update(state, reads("select 2"))
	if effects != nil {
		t.Errorf("pressed twice: %#v", effects)
	}
	after, effects := update(state, ConnectionOpened{ID: 2})
	want := []Effect{LoadSchema{Connection: 2}, Later{heartbeat, CheckDue{ID: 2}}, RunQuery{ID: 1, Connection: 2, Statement: "select 2", Limit: queryLimit}}
	if !reflect.DeepEqual(effects, want) || !strings.Contains(after.Notice, "Reconnected") {
		t.Errorf("%#v, %q", effects, after.Notice)
	}
	if after.Connection.Next != (Next{}) || after.Connection.Reopening {
		t.Errorf("remembers %+v", after.Connection)
	}

	// It fails again: not a word is run, and the next query tries again.
	failed, effects := update(state, ConnectionRefused{ID: 2, Problem: "no route"})
	if effects != nil || failed.Connection.Status != Dropped || failed.Connection.Problem != "no route" || failed.Connection.Next != (Next{}) || failed.Notice == "" {
		t.Errorf("%#v, %+v", effects, failed.Connection)
	}
	if again, effects := update(failed, reads("select 3")); len(effects) != 1 || again.Connection.ID != 3 {
		t.Errorf("tries once only: %#v", effects)
	}
}

// The new session lacks the transaction and the database that a change may
// count on.
func TestChangesDoNotRunOnANewSession(t *testing.T) {
	for _, careful := range []bool{true, false} {
		dropped, _ := update(steady(false), ConnectionChecked{ID: 1, Problem: "gone"})
		dropped.PromptForMutations = careful
		state, effects := update(dropped, reads("delete from users"))
		if Asking(state) || len(effects) != 1 || state.Connection.Status != Connecting {
			t.Fatalf("%#v", effects)
		}
		state, effects = update(state, ConnectionOpened{ID: 2})
		if len(slicesWithout[RunQuery](effects)) != len(effects) || !strings.Contains(state.Notice, "not run") {
			t.Errorf("%#v, %q", effects, state.Notice)
		}
		if state, _ = update(state, reads("delete from users")); Asking(state) != careful || state.Run.active() == careful {
			t.Error("the second time it is a query like any other")
		}
	}
	// A question from before the drop is about the old session.
	asked := steady(false)
	asked.PromptForMutations = true
	asked, _ = update(asked, reads("delete 1"), ConnectionChecked{ID: 1, Problem: "gone"})
	if state, effects := update(asked, keys("y")...); effects != nil || state.Run.active() || !strings.Contains(state.Notice, "did not run") {
		t.Errorf("%#v, %q", effects, state.Notice)
	}
}

func TestAutoReconnect(t *testing.T) {
	state, effects := update(steady(true), ConnectionChecked{ID: 1, Problem: "gone"})
	if !reflect.DeepEqual(effects, []Effect{CloseConnection{ID: 1}, opening(state)}) || state.Connection.ID != 2 {
		t.Fatalf("%#v", effects)
	}
	if ok, effects := update(state, ConnectionOpened{ID: 2}); ok.Connection.Status != Connected || !strings.Contains(ok.Notice, "Reconnected") || len(effects) != 2 {
		t.Errorf("%#v, %q", effects, ok.Notice)
	}

	// It tries less and less often, and then waits for the user.
	var pauses []time.Duration
	for state.Connection.Attempt > 0 {
		id := state.Connection.ID
		state, effects = update(state, ConnectionRefused{ID: id, Problem: "no route"})
		if len(effects) == 0 {
			break
		}
		later := effects[0].(Later)
		pauses = append(pauses, later.After)
		if len(effects) != 1 || later.Event != (RetryDue{ID: id}) || state.Connection.Status != Dropped {
			t.Fatalf("%#v", effects)
		}
		state, effects = update(state, later.Event)
		if len(effects) != 1 || state.Connection.ID != id+1 || state.Connection.Status != Connecting {
			t.Fatalf("%#v", effects)
		}
	}
	if !reflect.DeepEqual(pauses, retries[1:]) || state.Connection.Status != Dropped || !strings.Contains(state.Notice, "next query") {
		t.Errorf("pauses %v, %+v, %q", pauses, state.Connection, state.Notice)
	}
	if _, effects = update(state, reads("select 1")); len(effects) != 1 {
		t.Errorf("a query after giving up: %#v", effects)
	}
}

func TestAutoReconnectNeverRepeatsAQuery(t *testing.T) {
	state, _ := update(steady(true), reads("select 1"), QueryFailed{ID: 1, Problem: "gone", ConnectionLost: true})
	state, effects := update(state, ConnectionOpened{ID: 2})
	if state.Connection.Status != Connected || len(slicesWithout[RunQuery](effects)) != len(effects) || state.Run.Status != Failed {
		t.Errorf("%#v", effects)
	}
}

// Nobody has to wait for the pause between two attempts.
func TestQueryDuringAPause(t *testing.T) {
	paused, _ := update(steady(true), ConnectionChecked{ID: 1, Problem: "gone"}, ConnectionRefused{ID: 2, Problem: "no route"})
	state, effects := update(paused, reads("select 1"))
	if len(effects) != 1 || state.Connection.ID != 3 {
		t.Fatalf("%#v", effects)
	}
	if after, effects := update(state, RetryDue{ID: 2}); effects != nil || after.Connection != state.Connection {
		t.Errorf("the pause ends all the same: %#v", effects)
	}
	// The statement waits as long as we keep trying.
	state, _ = update(state, ConnectionRefused{ID: 3, Problem: "no route"}, RetryDue{ID: 3})
	if _, effects = update(state, ConnectionOpened{ID: 4}); effects[len(effects)-1] != (RunQuery{ID: 1, Connection: 4, Statement: "select 1", Limit: queryLimit}) {
		t.Errorf("%#v", effects)
	}
}

func TestGivingUp(t *testing.T) {
	inSidebar := func(state State) State { state, _ = update(state, keys("ctrl+w h")...); return state }
	trying, _ := update(steady(true), ConnectionChecked{ID: 1, Problem: "gone"})
	state, effects := update(inSidebar(trying), keys("ctrl+c")...)
	if !reflect.DeepEqual(effects, []Effect{CloseConnection{ID: 2}}) || state.Connection.Status != Dropped || state.Connection.Attempt != 0 {
		t.Errorf("trying: %#v, %+v", effects, state.Connection)
	}
	if after, effects := update(state, ConnectionOpened{ID: 2}); after.Connection.Status != Dropped || !reflect.DeepEqual(effects, []Effect{CloseConnection{ID: 2}}) {
		t.Errorf("a late success: %#v", effects)
	}
	paused, _ := update(inSidebar(trying), ConnectionRefused{ID: 2, Problem: "x"})
	state, _ = update(paused, keys("ctrl+c")...)
	if _, effects = update(state, RetryDue{ID: 2}); effects != nil {
		t.Errorf("paused: %#v", effects)
	}
	// What the connection took with it is still news when the next one opens.
	for name, given := range map[string][]Event{"trying": nil, "paused": {ConnectionRefused{ID: 2, Problem: "x"}}} {
		lost, _ := play(changing(), []Event{Resized{Width: 100, Height: 30}})
		lost.Profiles[0].AutoReconnect, lost.Profiles[0].Syntax.Reading = true, map[string][]string{"select": nil}
		lost, _ = update(lost, ConnectionChecked{ID: 1, Problem: "gone"})
		lost, _ = update(inSidebar(lost), append(given, keys("ctrl+c")...)...)
		if lost.Connection.Attempt != 0 {
			t.Fatalf("%s: %+v", name, lost.Connection)
		}
		again, _ := update(lost, keys("ctrl+w l")...)
		again, _ = update(again, reads("select 1"))
		if again, _ = update(again, ConnectionOpened{ID: again.Connection.ID}); !strings.Contains(again.Notice, "transaction was lost") {
			t.Errorf("%s: %q", name, again.Notice)
		}
	}
	// The first attempt can take long too.
	first := inSidebar(steady(false))
	first, _ = update(first, append(keys("- j enter"), keys("ctrl+c")...)...)
	if first.Connection.Status != Disconnected {
		t.Errorf("first: %+v", first.Connection)
	}
	if state, effects = update(inSidebar(steady(false)), keys("ctrl+c")...); effects != nil || state.Connection.Status != Connected {
		t.Errorf("closes a connection that works: %#v", effects)
	}
}

func TestReconnectingWithAPassword(t *testing.T) {
	state := inSidebar(append(keys("enter"), PasswordFound{ID: 1, Password: secret("old")}, ConnectionOpened{ID: 1})...)
	state.Profiles[0].AutoReconnect = true
	state, effects := update(state, ConnectionChecked{ID: 1, Problem: "gone"})
	if !reflect.DeepEqual(effects, []Effect{CloseConnection{ID: 1}, FindPassword{ID: 2, Profile: "work"}}) {
		t.Fatalf("%#v", effects)
	}
	// Trying a wrong password again and again could lock the account.
	state, effects = update(state, PasswordFound{ID: 2, Password: secret("old")}, ConnectionRefused{ID: 2, PasswordRejected: true, Problem: "denied"})
	if state.Connection.Status != AskingPassword || len(slicesWithout[Later](effects)) != len(effects) {
		t.Fatalf("%#v, %+v", effects, state.Connection)
	}
	state, _ = update(state, append(keys("n e w enter"), ConnectionOpened{ID: 2})...)
	if state.Connection.Status != Connected || !strings.Contains(state.Notice, "Reconnected") {
		t.Errorf("%+v, %q", state.Connection, state.Notice)
	}
}

// What we know of the database stays in sight, and leads back to it.
func TestTheTreeOutlivesTheConnection(t *testing.T) {
	state, _ := play(browsing(), keys("ctrl+w h j"))
	before, table := outline(state), state.Selected
	state, _ = update(state, ConnectionChecked{ID: 1, Problem: "gone"})
	if outline(state) != before || state.Selected != table {
		t.Fatalf("%s\nwant\n%s", outline(state), before)
	}
	state, effects := update(state, keys("i")...)
	if len(effects) != 1 || state.Connection.Status != Connecting || state.Detail.Open {
		t.Fatalf("i: %#v", effects)
	}
	opened, effects := update(state, ConnectionOpened{ID: 2})
	if _, ok := effects[len(effects)-1].(Inspect); !ok || !opened.Detail.Open {
		t.Errorf("i was forgotten: %#v", effects)
	}
	moved, _ := update(state, keys("k")...)
	if moved, effects = update(moved, ConnectionOpened{ID: 2}); moved.Detail.Open {
		t.Errorf("shows what the user has left: %#v", effects)
	}

	state, _ = update(state, ConnectionRefused{ID: 2, Problem: "x"})
	if after, effects := update(state, keys("ctrl+l")...); len(effects) != 1 || after.Connection.Status != Connecting {
		t.Errorf("ctrl+l: %#v", effects)
	}
	if after, effects := update(state, keys("- enter")...); len(effects) != 1 || after.Connection.Status != Connecting || !strings.Contains(outline(after), "customers") {
		t.Errorf("enter: %#v", effects)
	}
}

// Whatever happens in whatever order, these hold.
func TestReconnectingIsSafe(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4))
	typed := strings.Fields("ctrl+w h j k l enter i s ctrl+c ctrl+l y n esc e v x - X")
	statements := []string{"select 1", "delete 1", "select 2"}
	for range 3000 {
		state := steady(random.IntN(2) == 0)
		state.PromptForMutations = random.IntN(2) == 0
		pressed := map[string]int{}
		open := map[int]bool{1: true}
		for range 60 {
			id := max(state.Connection.ID-random.IntN(2), 1)
			var event Event
			switch random.IntN(15) {
			case 0:
				event = ConnectionChecked{ID: id, Problem: "gone"}
			case 1, 2:
				event = ConnectionOpened{ID: state.Connection.ID}
				if state.Connection.Status != Connecting {
					continue
				}
				open[state.Connection.ID] = true
			case 3:
				event = ConnectionRefused{ID: id, Problem: "x"}
			case 4:
				event = RetryDue{ID: id}
			case 5:
				event = CheckDue{ID: id}
			case 6:
				event = QueryFailed{ID: state.Run.ID, Problem: "x", ConnectionLost: random.IntN(2) == 0}
			case 7:
				event = QueryFinished{ID: state.Run.ID, Result: db.Result{Columns: []string{"a"}, Rows: table(2, 1).Rows}}
			case 8, 9:
				statement := statements[random.IntN(3)]
				pressed[statement]++
				event = reads(statement)
			default:
				event = keys(typed[random.IntN(len(typed))])[0]
			}
			before := state
			var effects []Effect
			state, effects = Update(state, event)
			for _, effect := range effects {
				switch effect := effect.(type) {
				case RunQuery:
					if pressed[effect.Statement]--; pressed[effect.Statement] < 0 {
						t.Fatalf("ran %q more often than asked", effect.Statement)
					}
					if effect.Connection != state.Connection.ID || state.Connection.Status != Connected {
						t.Fatalf("runs on %d, connected to %+v", effect.Connection, state.Connection)
					}
					if _, opened := event.(ConnectionOpened); opened && sqltext.Changes(effect.Statement, currentProfile(state).Syntax) {
						t.Fatalf("%q ran by itself on a new session", effect.Statement)
					}
				case OpenConnection:
					if len(open) > 0 {
						for id := range open {
							closed := false
							for _, other := range effects {
								closed = closed || other == Effect(CloseConnection{ID: id})
							}
							if !closed {
								t.Fatalf("opens %d while %d is open, after %#v in %+v", effect.ID, id, event, before.Connection)
							}
						}
					}
				default:
				}
			}
			for _, effect := range effects {
				if closing, ok := effect.(CloseConnection); ok {
					delete(open, closing.ID)
				}
			}
			if state.Connection.Status == Connected && state.Connection.Next != (Next{}) {
				t.Fatalf("still waits for %+v", state.Connection.Next)
			}
		}
	}
}

// Whoever reconnects with a query is in the editor, and needs a way out there.
func TestStoppingFromTheEditor(t *testing.T) {
	dropped, _ := update(steady(false), ConnectionChecked{ID: 1, Problem: "gone"})
	trying, _ := update(dropped, reads("select 1"))
	state, effects := update(trying, keys("ctrl+c")...)
	if !reflect.DeepEqual(effects, []Effect{CloseConnection{ID: 2}}) || state.Connection.Status != Dropped || state.Connection.Next != (Next{}) {
		t.Errorf("%#v, %+v", effects, state.Connection)
	}
	// Otherwise the key is Neovim's.
	if _, effects := update(dropped, keys("ctrl+c")...); !reflect.DeepEqual(effects, []Effect{SendKeys{Keys: "<C-c>"}}) {
		t.Errorf("nothing to stop: %#v", effects)
	}
}

func TestAPasswordThatNoLongerWorks(t *testing.T) {
	state := browsing()
	state.Focus, state.PromptForMutations = Query, false
	state.Profiles = slices.Clone(state.Profiles)
	state.Profiles[0].Password = true
	state.Passwords = map[string]db.Secret{state.Profiles[0].Name: db.NewSecret("old")}
	state, _ = update(state, ConnectionChecked{ID: 1, Problem: "gone"}, reads("select 1"), ConnectionRefused{ID: 2, Problem: "denied", PasswordRejected: true})
	if state.Connection.Status != AskingPassword || !strings.Contains(state.Notice, "password") {
		t.Errorf("the editor says nothing: %q, %+v", state.Notice, state.Connection)
	}
	state, _ = update(state, keys("ctrl+w h esc")...)
	if state.Connection.Status != Dropped || !strings.Contains(outline(state), "customers") {
		t.Errorf("after esc: %+v\n%s", state.Connection, outline(state))
	}
}

// The answer comes late. By then the user may be elsewhere, and a tab that takes
// the focus would catch their next keys.
func TestInspectingAfterReconnecting(t *testing.T) {
	dropped, _ := update(browsing(), append(keys("j"), ConnectionChecked{ID: 1, Problem: "gone"})...)
	asked, _ := update(dropped, keys("i")...)
	inspects := func(effects []Effect) bool {
		return slices.ContainsFunc(effects, func(e Effect) bool { _, ok := e.(Inspect); return ok })
	}
	if _, effects := update(asked, ConnectionOpened{ID: 2}); !inspects(effects) {
		t.Errorf("forgot what it was for: %#v", effects)
	}
	for typed, want := range map[string]Pane{"i": Sidebar, "I": Results} {
		opening, _ := update(dropped, keys(typed)...)
		if opened, effects := update(opening, ConnectionOpened{ID: 2}); opening.Focus != Sidebar || opened.Focus != want || !inspects(effects) {
			t.Errorf("%s: focus %s and then %s", typed, opening.Focus, opened.Focus)
		}
	}
	if _, effects := update(asked, append(keys("j"), ConnectionOpened{ID: 2})...); inspects(effects) {
		t.Errorf("on another line: %#v", effects)
	}
	if _, effects := update(asked, append(keys("ctrl+w l"), ConnectionOpened{ID: 2})...); inspects(effects) {
		t.Errorf("in the editor: %#v", effects)
	}
}
