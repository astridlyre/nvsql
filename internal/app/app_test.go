package app

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/keymap"
)

// atQuery is a new state, with the focus on the query pane.
func atQuery(profiles ...config.Profile) State {
	state := New(profiles...)
	state.Focus, state.Previous = Query, ""
	return state
}

func TestKeys(t *testing.T) {
	// Each case starts from New and names only what it expects to differ.
	tests := []struct {
		name        string
		keys        string // separated by spaces
		want        func(*State)
		wantEffects []Effect
	}{
		{name: "left goes to the sidebar", keys: "ctrl+w h", want: func(s *State) { s.Focus, s.Previous = Sidebar, Query }},
		{name: "right comes back", keys: "ctrl+w h ctrl+w l", want: func(s *State) { s.Previous = Sidebar }},
		{name: "down shows the drawer and enters it", keys: "ctrl+w j", want: func(s *State) {
			s.Focus, s.Previous, s.ResultsHidden = Results, Query, false
		}},
		{name: "up leaves the drawer open", keys: "ctrl+w j ctrl+w k", want: func(s *State) {
			s.Previous, s.ResultsHidden = Results, false
		}},
		{name: "left works from the drawer too", keys: "ctrl+w j ctrl+w h", want: func(s *State) {
			s.Focus, s.Previous, s.ResultsHidden = Sidebar, Results, false
		}},
		{name: "no pane that way", keys: "ctrl+w k ctrl+w l", want: func(*State) {}},
		{name: "nothing above, below or left of the sidebar", keys: "ctrl+w h ctrl+w k ctrl+w j ctrl+w h", want: func(s *State) {
			s.Focus, s.Previous = Sidebar, Query
		}},

		// Right from the sidebar leads to the query pane, so only a remembered
		// pane can lead back to the results.
		{name: "previous returns to where we came from", keys: "ctrl+w j ctrl+w h ctrl+w p", want: func(s *State) {
			s.Focus, s.Previous, s.ResultsHidden = Results, Sidebar, false
		}},
		{name: "previous twice swaps back", keys: "ctrl+w j ctrl+w h ctrl+w p ctrl+w p", want: func(s *State) {
			s.Focus, s.Previous, s.ResultsHidden = Sidebar, Results, false
		}},
		{name: "previous with ctrl held down", keys: "ctrl+w h ctrl+w ctrl+p", want: func(s *State) { s.Previous = Sidebar }},
		{name: "no previous pane at the start", keys: "ctrl+w p", want: func(*State) {}},
		{name: "a move that goes nowhere is not remembered", keys: "ctrl+w j ctrl+w h ctrl+w h ctrl+w p", want: func(s *State) {
			s.Focus, s.Previous, s.ResultsHidden = Results, Sidebar, false
		}},
		{name: "previous shows a pane that was hidden", keys: "ctrl+w h ctrl+w q ctrl+w p", want: func(s *State) {
			s.Focus, s.Previous = Sidebar, Query
		}},
		{name: "previous ends the zoom", keys: "ctrl+w h ctrl+w o ctrl+w p", want: func(s *State) { s.Previous = Sidebar }},

		{name: "an unfinished sequence is remembered", keys: "ctrl+w", want: func(s *State) { s.PendingKeys = "ctrl+w" }},
		{name: "a wrong key cancels it", keys: "ctrl+w x h", want: func(*State) {}},
		{name: "escape cancels it", keys: "ctrl+w esc h", want: func(*State) {}},

		{name: "hiding the drawer returns to the query", keys: "ctrl+w j ctrl+w q", want: func(s *State) { s.Previous = Results }},
		{name: "hiding the sidebar returns to the query", keys: "ctrl+w h ctrl+w q", want: func(s *State) {
			s.Previous, s.SidebarHidden = Sidebar, true
		}},
		{name: "moving to a hidden sidebar shows it", keys: "ctrl+w h ctrl+w q ctrl+w h", want: func(s *State) {
			s.Focus, s.Previous = Sidebar, Query
		}},
		{name: "the query pane cannot be hidden", keys: "ctrl+w q", want: func(*State) {}},

		{name: "zoom", keys: "ctrl+w h ctrl+w o", want: func(s *State) {
			s.Focus, s.Previous, s.Zoomed = Sidebar, Query, true
		}},
		{name: "zoom again restores", keys: "ctrl+w h ctrl+w o ctrl+w o", want: func(s *State) { s.Focus, s.Previous = Sidebar, Query }},
		{name: "moving away ends the zoom", keys: "ctrl+w h ctrl+w o ctrl+w l", want: func(s *State) { s.Previous = Sidebar }},
		{name: "a move that goes nowhere keeps the zoom", keys: "ctrl+w h ctrl+w o ctrl+w h", want: func(s *State) {
			s.Focus, s.Previous, s.Zoomed = Sidebar, Query, true
		}},
		{name: "hiding a zoomed pane ends the zoom", keys: "ctrl+w h ctrl+w o ctrl+w q", want: func(s *State) {
			s.Previous, s.SidebarHidden = Sidebar, true
		}},

		{name: "quit before Neovim has started", keys: "ctrl+q", want: func(s *State) { s.Exited = true }, wantEffects: []Effect{Exit{}}},
		{name: "ordinary keys do nothing", keys: "e q r h j p enter", want: func(*State) {}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := atQuery()
			tt.want(&want)

			state, effects := play(atQuery(), keys(tt.keys))
			if !reflect.DeepEqual(state, want) {
				t.Errorf("state:\n got %+v\nwant %+v", state, want)
			}
			if !reflect.DeepEqual(effects, tt.wantEffects) {
				t.Errorf("effects = %#v, want %#v", effects, tt.wantEffects)
			}
		})
	}
}

// Terminals can resize at any moment, including halfway through a sequence.
func TestResizeKeepsEverythingElse(t *testing.T) {
	start, _ := play(atQuery(), keys("ctrl+w j ctrl+w o ctrl+w"))
	want := start
	want.Width, want.Height = 120, 40

	// The zoomed drawer covers the query pane, so the editor stays idle.
	got, effects := play(start, []Event{Resized{Width: 80, Height: 24}, Resized{Width: 120, Height: 40}})
	if !reflect.DeepEqual(got, want) {
		t.Errorf("state:\n got %+v\nwant %+v", got, want)
	}
	if effects != nil {
		t.Errorf("effects = %#v, want none", effects)
	}
}

func keys(sequence string) []Event {
	var events []Event
	for _, key := range strings.Fields(sequence) {
		text := ""
		if utf8.RuneCountInString(key) == 1 {
			text = key
		}
		if key == "space" {
			text = " "
		}
		events = append(events, KeyPressed{Key: key, Text: text})
	}
	return events
}

// play reduces events over a state, collecting every effect along the way but
// the ticks of the loader and all that comes later, which have tests of their own.
func play(state State, events []Event) (State, []Effect) {
	var all []Effect
	for _, event := range events {
		var effects []Effect
		state, effects = Update(state, event)
		all = append(all, slicesWithout[Later](slicesWithout[Tick](effects))...)
	}
	return state, all
}

// There is nothing to type in the query pane before a connection is chosen.
func TestStartsInTheSidebar(t *testing.T) {
	state, effects := play(New(local), []Event{Resized{Width: 100, Height: 30}})
	if state.Focus != Sidebar || KeyContext(state) != keymap.List || !slices.ContainsFunc(effects, func(e Effect) bool { _, ok := e.(StartEditor); return ok }) {
		t.Errorf("focus %s, %v", state.Focus, effects)
	}
	if state, _ = play(state, keys("ctrl+w p")); state.Focus != Query {
		t.Errorf("ctrl+w p goes to %s", state.Focus)
	}
}
