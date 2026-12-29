package app

import (
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
)

// ticks answers every Tick at once, as long as there are any,
// but at most limit times.
func ticks(state State, limit int) (State, int) {
	for n := range limit {
		if !state.Ticking {
			return state, n
		}
		state, _ = Update(state, Ticked{})
	}
	return state, limit
}

func loaders(state State) []Load {
	var shown []Load
	for _, load := range []Load{LoadingConnection, LoadingRetry, LoadingNames, LoadingRows, LoadingDetail, LoadingDefinition} {
		if _, ok := Loader(state, load); ok {
			shown = append(shown, load)
		}
	}
	return shown
}

func TestLoaders(t *testing.T) {
	listed := SchemaLoaded{Connection: 1, Schema: store}
	from := func(events ...Event) State {
		state, _ := play(browsing(), events)
		return state
	}
	fresh, _ := play(atQuery(local, local), append([]Event{Resized{Width: 100, Height: 30}}, keys("ctrl+w h enter")...))
	secret := local
	secret.Password = true
	asking, _ := play(atQuery(secret), append([]Event{Resized{Width: 100, Height: 30}}, keys("ctrl+w h enter")...))
	for _, tt := range []struct {
		name  string
		state State
		want  []Load
		ends  []Event // any one of them ends it
	}{
		{"connecting", fresh, []Load{LoadingConnection}, []Event{ConnectionRefused{ID: 1}}},
		{"the keyring", asking, []Load{LoadingConnection}, []Event{PasswordMissing{ID: 1}}},
		{"a pause", inPause(2), []Load{LoadingRetry}, []Event{keys("ctrl+c")[0]}},
		{"the first list", connected(), []Load{LoadingNames}, []Event{listed, SchemaFailed{Connection: 1}}},
		{"another list", from(keys("ctrl+l")...), []Load{LoadingNames}, []Event{listed, SchemaFailed{Connection: 1}}},
		{"a query", from(request), []Load{LoadingRows}, []Event{QueryFinished{ID: 1}, QueryFailed{ID: 1}, QueryFailed{ID: 1, ConnectionLost: true}}},
		{"cancelling", from(append([]Event{request}, keys("ctrl+w l ctrl+c")...)...), []Load{LoadingRows}, []Event{QueryFailed{ID: 1, Cancelled: true}}},
		{"indexes", from(keys("j i")...), []Load{LoadingDetail}, []Event{Inspected{ID: 1}, InspectionFailed{ID: 1}, keys("esc")[0]}},
		{"a definition", from(keys("j s")...), []Load{LoadingDefinition}, []Event{Inspected{ID: 1}, InspectionFailed{ID: 1}, keys("j")[0]}},
		{"two at once", from(append(keys("j i"), keys("ctrl+l")...)...), []Load{LoadingNames, LoadingDetail}, nil},
	} {
		if !tt.state.Ticking {
			t.Errorf("%s: no clock", tt.name)
		}
		if got := loaders(tt.state); got != nil {
			t.Errorf("%s: %v shows at once", tt.name, got)
		}
		waiting, n := ticks(tt.state, 5)
		if got := loaders(waiting); n != 5 || !slices.Equal(got, tt.want) {
			t.Errorf("%s: after %d ticks %v, want %v", tt.name, n, got, tt.want)
		}
		for _, end := range tt.ends {
			after, _ := play(waiting, []Event{end})
			if got := loaders(after); got != nil {
				t.Errorf("%s: %v still shows after %#v", tt.name, got, end)
			}
			if _, n := ticks(after, 5); n != 1 {
				t.Errorf("%s: %d more ticks after %#v", tt.name, n, end)
			}
		}
	}
}

// inPause has tried a number of times to connect again, and waits for the next.
func inPause(tries int) State {
	state := browsing()
	state.Profiles = slices.Clone(state.Profiles)
	for i := range state.Profiles {
		state.Profiles[i].AutoReconnect = true
	}
	state, _ = play(state, []Event{ConnectionChecked{ID: 1, Problem: "gone"}})
	for i := range tries {
		if i > 0 {
			state, _ = play(state, []Event{RetryDue{ID: state.Connection.ID}})
		}
		state, _ = play(state, []Event{ConnectionRefused{ID: state.Connection.ID, Problem: "no route"}})
	}
	return state
}

// The user can count along until the next attempt.
func TestPause(t *testing.T) {
	for tries := 1; tries < len(retries); tries++ {
		state := inPause(tries)
		if left, ok := Pause(state); !ok || left != retries[tries] {
			t.Fatalf("after %d tries %v, %v, want %v", tries, left, ok, retries[tries])
		}
		for n := 1; n <= 5; n++ {
			state, _ = Update(state, Ticked{})
			if left, _ := Pause(state); left != retries[tries]-time.Duration(n)*TickInterval {
				t.Errorf("after %d tries and %d ticks: %v", tries, n, left)
			}
		}
		// A late clock must not show a time that is over.
		if state, _ = ticks(state, 400); state.Waits[LoadingRetry].Ticks != 405 {
			t.Fatalf("the clock stopped at %d", state.Waits[LoadingRetry].Ticks)
		}
		if left, ok := Pause(state); left != 0 || !ok {
			t.Errorf("overdue: %v, %v", left, ok)
		}
		again, _ := play(state, []Event{RetryDue{ID: state.Connection.ID}})
		if _, ok := Pause(again); ok || again.Connection.Status != Connecting {
			t.Errorf("connecting again: %+v", again.Connection)
		}
	}
	if left, ok := Pause(inPause(len(retries))); ok {
		t.Errorf("no attempt is coming, but in %v", left)
	}
	if _, ok := Pause(browsing()); ok {
		t.Error("nothing is wrong")
	}
}

// A message from before would hide what goes on, for as long as that takes.
func TestOldMessagesGo(t *testing.T) {
	state := inPause(1)
	state.Notice = "Still connecting."
	state, _ = play(state, []Event{RetryDue{ID: state.Connection.ID}, ConnectionRefused{ID: state.Connection.ID + 1, Problem: "no route"}})
	if state.Notice != "" || state.Connection.Attempt == 0 {
		t.Errorf("in a pause: %q", state.Notice)
	}
	state = browsing()
	state.Profiles = slices.Clone(state.Profiles)
	state.Profiles[0].AutoReconnect = true
	state.Notice = "Could not list the tables: invalid connection"
	if state, _ = play(state, []Event{ConnectionChecked{ID: 1, Problem: "gone"}}); state.Notice != "" {
		t.Errorf("connecting again: %q", state.Notice)
	}
}

func TestWaited(t *testing.T) {
	state, _ := play(browsing(), []Event{request})
	if state, _ = ticks(state, 25); Waited(state, LoadingRows) != 2500*time.Millisecond || Waited(state, LoadingDetail) != 0 {
		t.Errorf("%v, %v", Waited(state, LoadingRows), Waited(state, LoadingDetail))
	}
}

func TestLoaderMoves(t *testing.T) {
	state, _ := play(browsing(), []Event{request})
	var pictures []int
	for range 6 {
		if picture, ok := Loader(state, LoadingRows); ok {
			pictures = append(pictures, picture)
		}
		state, _ = Update(state, Ticked{})
	}
	if !slices.Equal(pictures, []int{0, 1, 2, 3}) {
		t.Errorf("pictures %v", pictures)
	}
	old := maps.Clone(state.Waits)
	if _, _ = ticks(state, 3); !maps.Equal(old, state.Waits) {
		t.Errorf("an old state changed: %v", state.Waits)
	}
	// A new query is patient again, though the clock was running all along.
	state, _ = play(state, []Event{QueryFailed{ID: 1}, request})
	if got := loaders(state); got != nil {
		t.Errorf("at once: %v", got)
	}
	// Even if the one before ended in the same moment.
	loading, _ := ticks(func() State { s, _ := play(browsing(), keys("j i")); return s }(), 5)
	if again, _ := play(loading, keys("i")); loaders(again) != nil {
		t.Errorf("another question shows at once: %v", loaders(again))
	}
}

// Many events happen while something loads. Each must not start a clock of its
// own, or the loader would go faster and faster, and none may stop it.
func TestThereIsOneClock(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4))
	for range 200 {
		state, waiting := browsing(), 0
		if state.Ticking {
			waiting = 1
		}
		for range 80 {
			var events []Event
			switch random.IntN(8) {
			case 0, 1:
				if waiting == 0 {
					continue
				}
				waiting--
				events = []Event{Ticked{}}
			case 2:
				events = []Event{request}
			case 3:
				events = []Event{QueryFinished{ID: state.Run.ID, Result: table(1, 1)}, QueryFailed{ID: state.Run.ID, Cancelled: true}}
			case 4:
				events = []Event{SchemaLoaded{Connection: state.Connection.ID, Schema: store}, ConnectionOpened{ID: state.Connection.ID}}[random.IntN(2):][:1]
			case 5:
				events = []Event{Inspected{ID: state.Asked.ID}, InspectionFailed{ID: state.Asked.ID}}[random.IntN(2):][:1]
			default:
				pool := []string{"j", "k", "i", "s", "ctrl+l", "esc", "l", "h", "enter", "G", "ctrl+w h", "ctrl+w l", "ctrl+c"}
				events = keys(pool[random.IntN(len(pool))])
			}
			for _, event := range events {
				var effects []Effect
				state, effects = Update(state, event)
				waiting += len(effects) - len(slicesWithout[Tick](effects))
				if waiting > 1 || state.Ticking != (waiting == 1) {
					t.Fatalf("%d clocks after %#v, ticking %v", waiting, event, state.Ticking)
				}
				if len(state.Waits) > 0 && waiting == 0 {
					t.Fatalf("waiting for %v without a clock", state.Waits)
				}
			}
		}
	}
}

// An idle app must not draw ten times a second.
func TestNoClockWhenIdle(t *testing.T) {
	state, _ := ticks(browsing(), 5)
	if state.Ticking || state.Waits != nil {
		t.Errorf("ticking %v, waits %v", state.Ticking, state.Waits)
	}
	if _, effects := Update(state, KeyPressed{Key: "j", Text: "j"}); len(effects) != len(slicesWithout[Tick](effects)) {
		t.Error("a key starts the clock")
	}
	after, _ := play(state, []Event{SchemaLoaded{Connection: 1, Schema: db.Schema{}}})
	if after.Ticking {
		t.Error("an answer starts the clock")
	}
}

// Loads returns the ID under which something loads, or 0.
func Loads(state State, load Load) int {
	if id, loading := loads[load](state); loading {
		return id
	}
	return 0
}
