package keymap

import (
	"slices"
	"strings"
	"testing"
)

func TestResolve(t *testing.T) {
	bindings := []Binding{
		{Keys: []string{"ctrl+w h", "ctrl+w left"}, Action: FocusLeft},
		{In: Panel, Keys: []string{"ctrl+w q"}, Action: HidePane},
		{In: Panel, Keys: []string{"g g"}, Action: ToggleZoom},
		{Keys: []string{"ctrl+q"}, Action: Quit},
	}

	tests := []struct {
		name         string
		in           Context
		pending, key string
		want         Match
	}{
		{name: "single key", in: Query, key: "ctrl+q", want: Match{Action: Quit}},
		{name: "first key of a sequence waits", in: Query, key: "ctrl+w", want: Match{Pending: "ctrl+w"}},
		{name: "second key completes it", in: Query, pending: "ctrl+w", key: "h", want: Match{Action: FocusLeft}},
		{name: "alternative sequence", in: Panel, pending: "ctrl+w", key: "left", want: Match{Action: FocusLeft}},
		{name: "second key alone means nothing", in: Panel, key: "h"},
		{name: "wrong second key", in: Panel, pending: "ctrl+w", key: "x"},
		{name: "a single-key binding does not fire mid-sequence", in: Panel, pending: "ctrl+w", key: "ctrl+q"},
		{name: "part of a key name is not a prefix", in: Panel, key: "ctrl"},
		{name: "panel binding in a panel", in: Panel, pending: "ctrl+w", key: "q", want: Match{Action: HidePane}},
		{name: "panel binding in the query pane", in: Query, pending: "ctrl+w", key: "q"},
		{name: "panel prefix in a panel", in: Panel, key: "g", want: Match{Pending: "g"}},
		{name: "panel prefix does not swallow keys in the query pane", in: Query, key: "g"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Resolve(bindings, tt.in, tt.pending, tt.key); got != tt.want {
				t.Errorf("Resolve() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestHints(t *testing.T) {
	bindings := []Binding{
		{Keys: []string{"ctrl+w h", "ctrl+w left"}, Help: "move"},
		{Keys: []string{"ctrl+q"}, Help: "quit"},
		{Keys: []string{"ctrl+w l"}, Help: "move"},
		{Keys: []string{"g m"}, Help: "move"},
		{In: Panel, Keys: []string{"ctrl+w o"}, Help: "zoom"},
		{Keys: []string{"x"}},
	}
	tests := []struct {
		in   Context
		want []string
	}{
		{in: Panel, want: []string{"ctrl+w h/l move", "ctrl+q quit", "g m move", "ctrl+w o zoom"}},
		{in: Query, want: []string{"ctrl+w h/l move", "ctrl+q quit", "g m move"}},
	}
	for _, tt := range tests {
		t.Run(string(tt.in), func(t *testing.T) {
			if got := Hints(bindings, tt.in); !slices.Equal(got, tt.want) {
				t.Errorf("Hints() = %q, want %q", got, tt.want)
			}
		})
	}
}

// Guards the table itself: a sequence that repeats or begins another one would
// make the second binding unreachable.
func TestDefaultHasNoConflicts(t *testing.T) {
	type entry struct {
		in   Context
		keys string
	}
	var entries []entry
	for _, binding := range Default {
		for _, keys := range binding.Keys {
			entries = append(entries, entry{binding.In, keys})
		}
	}
	for i, a := range entries {
		for j, b := range entries {
			overlap := a.in == b.in || a.in == Anywhere || b.in == Anywhere
			if i != j && overlap && strings.HasPrefix(b.keys+" ", a.keys+" ") {
				t.Errorf("%q (%s) hides %q (%s)", a.keys, a.in, b.keys, b.in)
			}
		}
	}
}
