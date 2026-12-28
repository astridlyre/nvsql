// Package keymap holds key bindings as data.
package keymap

import (
	"slices"

	"flat9.dev/nvsql/internal/app"
)

// Binding maps keys, named as Bubble Tea names them, to an event.
type Binding struct {
	Keys  []string
	Help  string
	Event app.Event
}

// Default is the built-in keymap. Treat it as read-only.
var Default = []Binding{
	{Keys: []string{"q", "ctrl+c"}, Help: "quit", Event: app.Quit{}},
}

// Lookup returns the event bound to key, if there is one.
func Lookup(bindings []Binding, key string) (app.Event, bool) {
	for _, binding := range bindings {
		if slices.Contains(binding.Keys, key) {
			return binding.Event, true
		}
	}
	return nil, false
}
