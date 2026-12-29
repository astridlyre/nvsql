// Package keymap holds key bindings as data and turns key presses into actions.
package keymap

import (
	"slices"
	"strings"
)

// Context says where a binding applies.
type Context string

const (
	// Anywhere bindings work in every pane.
	Anywhere Context = ""
	// Panel bindings work in every pane except the query pane.
	Panel Context = "panel"
	// Query bindings work only in the query pane.
	Query Context = "query"
)

// Action is what the user meant by a key sequence.
type Action string

const (
	FocusLeft   Action = "focus left"
	FocusDown   Action = "focus down"
	FocusUp     Action = "focus up"
	FocusRight  Action = "focus right"
	JumpSidebar Action = "jump to sidebar"
	JumpQuery   Action = "jump to query"
	JumpResults Action = "jump to results"
	ToggleZoom  Action = "toggle zoom"
	HidePane    Action = "hide pane"
	Quit        Action = "quit"
)

// Binding maps key sequences to an action. Keys use Bubble Tea's names, and
// the keys of a sequence are separated by a space: "ctrl+w h". The first
// sequence is the one shown in hints.
type Binding struct {
	In     Context
	Keys   []string
	Action Action
	Help   string
}

// Default is the built-in keymap. Treat it as read-only. The status bar shows
// hints in this order and drops the last ones when space runs out.
var Default = []Binding{
	{Keys: []string{"ctrl+w h", "ctrl+w ctrl+h", "ctrl+w left"}, Action: FocusLeft, Help: "move"},
	{Keys: []string{"ctrl+w j", "ctrl+w ctrl+j", "ctrl+w down"}, Action: FocusDown, Help: "move"},
	{Keys: []string{"ctrl+w k", "ctrl+w ctrl+k", "ctrl+w up"}, Action: FocusUp, Help: "move"},
	{Keys: []string{"ctrl+w l", "ctrl+w ctrl+l", "ctrl+w right"}, Action: FocusRight, Help: "move"},
	{In: Panel, Keys: []string{"e"}, Action: JumpSidebar, Help: "jump"},
	{In: Panel, Keys: []string{"q"}, Action: JumpQuery, Help: "jump"},
	{In: Panel, Keys: []string{"r"}, Action: JumpResults, Help: "jump"},
	{In: Panel, Keys: []string{"ctrl+w o", "ctrl+w ctrl+o"}, Action: ToggleZoom, Help: "zoom"},
	{Keys: []string{"ctrl+q"}, Action: Quit, Help: "quit"},
	{In: Panel, Keys: []string{"ctrl+w q"}, Action: HidePane, Help: "hide"},
}

// Match is the result of adding one key to the keys already typed. At most one
// field is set; both are empty when the keys are not bound to anything.
type Match struct {
	Action  Action
	Pending string // an unfinished sequence, waiting for its next key
}

// Resolve looks up pending followed by key.
func Resolve(bindings []Binding, in Context, pending, key string) Match {
	typed := strings.TrimPrefix(pending+" "+key, " ")
	unfinished := false
	for _, binding := range bindings {
		if !binding.appliesIn(in) {
			continue
		}
		if slices.Contains(binding.Keys, typed) {
			return Match{Action: binding.Action}
		}
		unfinished = unfinished || slices.ContainsFunc(binding.Keys, func(keys string) bool {
			return strings.HasPrefix(keys, typed+" ")
		})
	}
	if unfinished {
		return Match{Pending: typed}
	}
	return Match{}
}

// Hints describes the bindings available in a context, merging those that
// share a prefix and help text: "ctrl+w h/j/k/l move".
func Hints(bindings []Binding, in Context) []string {
	type group struct{ prefix, help string }
	var order []group
	lastKeys := map[group][]string{}

	for _, binding := range bindings {
		if binding.Help == "" || !binding.appliesIn(in) {
			continue
		}
		shown := binding.Keys[0]
		split := strings.LastIndex(shown, " ") + 1
		g := group{prefix: shown[:split], help: binding.Help}
		if _, seen := lastKeys[g]; !seen {
			order = append(order, g)
		}
		lastKeys[g] = append(lastKeys[g], shown[split:])
	}

	hints := make([]string, len(order))
	for i, g := range order {
		hints[i] = g.prefix + strings.Join(lastKeys[g], "/") + " " + g.help
	}
	return hints
}

func (b Binding) appliesIn(in Context) bool {
	return b.In == Anywhere || b.In == in
}
