package app

import (
	"math/rand/v2"
	"slices"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
)

func TestPassing(t *testing.T) {
	own := []Event{request, QueryFinished{ID: 1, Result: table(3, 2)}}
	about := append(slices.Clone(own), append(keys("j i"), Inspected{ID: 1, About: db.About{Indexes: []db.Index{{Name: "x"}}}})...)
	for _, tt := range []struct {
		name   string
		events []Event
		want   bool
	}{
		{"nothing yet", nil, false},
		{"their own result", own, false},
		{"a whole row", append(slices.Clone(own), keys("ctrl+w l ctrl+w j enter")...), true},
		{"and back", append(slices.Clone(own), keys("ctrl+w l ctrl+w j enter q")...), false},
		{"about a table", about, true},
		{"before the answer", append(slices.Clone(own), keys("j i")...), true},
		{"and back again", append(slices.Clone(about), keys("ctrl+w l ctrl+w j q")...), false},
		{"a look, still loading", append(slices.Clone(own), keys("j p")...), true},
		{"the history", append(slices.Clone(own), keys("g l")...), true},
	} {
		state, _ := play(withBrowse(), tt.events)
		if Passing(state, Results) != tt.want {
			t.Errorf("%s: %v", tt.name, !tt.want)
		}
		if Passing(state, Sidebar) || Passing(state, Query) {
			t.Errorf("%s: another pane too", tt.name)
		}
	}
	state := browsing()
	if state.Editor.Reading = true; !Passing(state, Query) || Passing(state, Results) {
		t.Error("a definition")
	}
}

// withBrowse is connected to a database whose tables can be looked into, and keeps
// a history.
func withBrowse() State {
	state := browsing()
	state.Profiles = slices.Clone(state.Profiles)
	state.Profiles[0].Syntax.Browse = "select * from <table>"
	state.Profiles[0].History, state.HistoryDir, state.QueryDir = true, "/h", "/q"
	return state
}

// Whatever happens, it is exactly what q closes.
func TestPassingIsWhatQCloses(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 6))
	pool := []string{"j", "k", "i", "I", "p", "enter", "enter", "esc", "q", "g l", "g s", "ctrl+w h", "ctrl+w j", "ctrl+w j", "ctrl+w l", "ctrl+c"}
	seen := map[bool]int{}
	for range 400 {
		state := withBrowse()
		for range 40 {
			var events []Event
			switch random.IntN(9) {
			case 0:
				events = []Event{request}
			case 1:
				events = []Event{QueryRequested{Text: "select 1; select 2; select 3", Selected: true, For: ToRun}}
			case 2:
				events = []Event{QueryFinished{ID: state.Run.ID, Result: table(2, 2)}}
			case 3:
				events = []Event{QueryFailed{ID: state.Run.ID, Problem: "oops"}}
			case 4:
				id := state.Detail.Run.ID
				events = map[List][]Event{
					"":           {Inspected{ID: state.Asked.ID, About: db.About{Indexes: []db.Index{{Name: "x"}}}}},
					PastRuns:     {HistoryLoaded{ID: id, Entries: []Entry{{Statement: "select 1"}}}},
					SavedQueries: {QueriesLoaded{ID: id, Queries: []SavedQuery{{Name: "x", Text: "select 1"}}}},
				}[state.Detail.List]
			default:
				events = keys(pool[random.IntN(len(pool))])
			}
			state, _ = play(state, events)
			context := KeyContext(state)
			if state.Focus != Results || state.PendingKeys != "" || context == keymap.Waiting || Asking(state) || state.Search.Open || state.Saving.Open {
				continue
			}
			action := keymap.Resolve(keymap.Default, context, "", "q").Action
			closes := action == keymap.CloseDetail || action == keymap.CloseRecord
			if seen[closes]++; Passing(state, Results) != closes {
				t.Fatalf("in %s q does %q, but passing is %v", context, action, !closes)
			}
		}
	}
	if seen[true] < 200 || seen[false] < 200 {
		t.Errorf("hardly tried: %v", seen)
	}
}
