package app

import (
	"reflect"
	"testing"
)

func TestUpdate(t *testing.T) {
	start := State{Version: "test", Usage: "usage"}

	tests := []struct {
		name        string
		events      []Event
		wantState   State
		wantEffects []Effect
	}{
		{
			name:      "the latest resize wins and the rest of the state is kept",
			events:    []Event{Resize{Width: 80, Height: 24}, Resize{Width: 120, Height: 40}},
			wantState: State{Version: "test", Usage: "usage", Width: 120, Height: 40},
		},
		{
			name:        "quit asks the shell to exit and leaves the state alone",
			events:      []Event{Resize{Width: 80, Height: 24}, Quit{}},
			wantState:   State{Version: "test", Usage: "usage", Width: 80, Height: 24},
			wantEffects: []Effect{Exit{}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state, effects := play(start, tt.events)
			if !reflect.DeepEqual(state, tt.wantState) {
				t.Errorf("state = %+v, want %+v", state, tt.wantState)
			}
			if !reflect.DeepEqual(effects, tt.wantEffects) {
				t.Errorf("effects = %#v, want %#v", effects, tt.wantEffects)
			}
		})
	}
}

// play reduces events over a state, collecting every effect along the way.
func play(state State, events []Event) (State, []Effect) {
	var all []Effect
	for _, event := range events {
		var effects []Effect
		state, effects = Update(state, event)
		all = append(all, effects...)
	}
	return state, all
}
