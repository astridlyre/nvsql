package keymap

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

var both = []Context{Grid, Query}

func TestResolve(t *testing.T) {
	bindings := []Binding{
		{In: both, Keys: []string{"ctrl+w h", "ctrl+w left"}, Action: FocusLeft},
		{In: []Context{Grid}, Keys: []string{"ctrl+w q"}, Action: HidePane},
		{In: []Context{Grid}, Keys: []string{"g g"}, Action: ToggleZoom},
		{In: both, Keys: []string{"ctrl+q"}, Action: Quit},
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
		{name: "alternative sequence", in: Grid, pending: "ctrl+w", key: "left", want: Match{Action: FocusLeft}},
		{name: "second key alone means nothing", in: Grid, key: "h"},
		{name: "wrong second key", in: Grid, pending: "ctrl+w", key: "x"},
		{name: "a single-key binding does not fire mid-sequence", in: Grid, pending: "ctrl+w", key: "ctrl+q"},
		{name: "part of a key name is not a prefix", in: Grid, key: "ctrl"},
		{name: "panel binding in a panel", in: Grid, pending: "ctrl+w", key: "q", want: Match{Action: HidePane}},
		{name: "panel binding in the query pane", in: Query, pending: "ctrl+w", key: "q"},
		{name: "panel prefix in a panel", in: Grid, key: "g", want: Match{Pending: "g"}},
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

func TestDescriptions(t *testing.T) {
	bindings := []Binding{
		{In: both, Keys: []string{"ctrl+w h", "ctrl+w left"}, Help: "move"},
		{In: both, Keys: []string{"ctrl+q"}, Help: "quit", Hint: true},
		{In: both, Keys: []string{"ctrl+w l"}, Help: "move"},
		{In: both, Keys: []string{"g m"}, Help: "move", Hint: true},
		{In: []Context{Grid}, Keys: []string{"home", "ctrl+w o"}, Help: "zoom"},
		{In: []Context{Prompt}, Keys: []string{"x"}, Help: "secret"},
		{In: []Context{List}, Keys: []string{"j"}, Help: "down, up"},
		{In: []Context{List}, Keys: []string{"k"}, Help: "down, up"},
	}
	for _, tt := range []struct {
		name      string
		got, want []Entry
	}{
		{"only what is worth it", Hints(bindings, Grid), []Entry{{"ctrl+q", "quit"}, {"g m", "move"}}},
		{"nothing here", Hints(bindings, Typing), nil},
		{"what can follow", Next(bindings, Grid, "ctrl+w"), []Entry{{"h l", "move"}, {"o", "zoom"}}},
		{"elsewhere less can", Next(bindings, Query, "ctrl+w"), []Entry{{"h l", "move"}}},
		{"part of a key", Next(bindings, Grid, "ctrl"), nil},
	} {
		if !slices.Equal(tt.got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.name, tt.got, tt.want)
		}
	}
	var all []Entry
	for _, section := range Guide(bindings) {
		if section.Title == "" || len(section.Entries) == 0 {
			t.Errorf("empty section %+v", section)
		}
		all = append(all, section.Entries...)
	}
	slices.SortFunc(all, func(a, b Entry) int { return strings.Compare(a.Keys, b.Keys) })
	if want := []Entry{{"ctrl+q", "quit"}, {"ctrl+w h/l", "move"}, {"g m", "move"}, {"home", "zoom"}, {"j/k", "down, up"}}; !slices.Equal(all, want) {
		t.Errorf("guide: %q, want %q", all, want)
	}
}

// Whatever is bound has to be findable.
func TestGuideIsComplete(t *testing.T) {
	var text strings.Builder
	for _, section := range Guide(Default) {
		for _, entry := range section.Entries {
			fmt.Fprintf(&text, "%s: %s %s\n", section.Title, entry.Keys, entry.Help)
		}
	}
	for _, binding := range Default {
		if binding.Help == "" {
			t.Errorf("%s has no description", binding.Action)
		}
		own := slices.ContainsFunc(binding.In, func(in Context) bool {
			return !slices.Contains([]Context{Prompt, Stopped, Stuck, Confirming, Naming, Replacing, Searching, Filtering, Abandoning, Reading, Titling, Deleting, Linked, Referring, Leading}, in)
		})
		last := binding.Keys[0][strings.LastIndex(binding.Keys[0], " ")+1:]
		listed := strings.Contains(text.String(), last) && strings.Contains(text.String(), " "+binding.Help+"\n")
		if own && !listed {
			t.Errorf("%s is missing from:\n%s", binding.Action, text.String())
		}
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
		for _, in := range binding.In {
			for _, keys := range binding.Keys {
				entries = append(entries, entry{in, keys})
			}
		}
	}
	for i, a := range entries {
		for j, b := range entries {
			if i != j && a.in == b.in && strings.HasPrefix(b.keys+" ", a.keys+" ") {
				t.Errorf("%q (%s) hides %q (%s)", a.keys, a.in, b.keys, b.in)
			}
		}
	}
}

// While typing, every key belongs to Neovim.
func TestDefaultBindsNothingWhileTyping(t *testing.T) {
	if hints := Hints(Default, Typing); len(hints) != 0 {
		t.Errorf("bound while typing: %q", hints)
	}
	for _, key := range []string{"ctrl+w", "ctrl+q", ":", "enter"} {
		if got := Resolve(Default, Typing, "", key); got != (Match{}) {
			t.Errorf("%q resolves to %+v", key, got)
		}
	}
}
