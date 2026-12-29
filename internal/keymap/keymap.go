// Package keymap holds key bindings as data and turns key presses into actions.
package keymap

import (
	"slices"
	"strings"
)

// Context says where a binding applies.
type Context string

const (
	// Grid is the pane with the rows of a result.
	Grid Context = "grid"
	// Waiting is the same pane while a query runs.
	Waiting Context = "waiting"
	// List is a pane that shows a list.
	List Context = "list"
	// Prompt is a pane that asks for text. Like Neovim's command line, it
	// takes every key that types something.
	Prompt Context = "prompt"
	// Query is the query pane while Neovim is ready for commands.
	Query Context = "query"
	// Typing is the query pane while text is typed. Every key goes to Neovim,
	// so nothing is bound here.
	Typing Context = "typing"
	// Stopped is the query pane when Neovim is not running.
	Stopped Context = "stopped"
)

// Action is what the user meant by a key sequence.
type Action string

const (
	FocusLeft       Action = "focus left"
	FocusDown       Action = "focus down"
	FocusUp         Action = "focus up"
	FocusRight      Action = "focus right"
	FocusPrevious   Action = "focus previous"
	ToggleZoom      Action = "toggle zoom"
	HidePane        Action = "hide pane"
	OpenCommandLine Action = "open command line"
	RestartEditor   Action = "restart editor"
	SelectNext      Action = "select next"
	SelectPrevious  Action = "select previous"
	SelectFirst     Action = "select first"
	SelectLast      Action = "select last"
	SelectPageDown  Action = "select page down"
	SelectPageUp    Action = "select page up"
	Refresh         Action = "refresh"
	Choose          Action = "choose"
	Submit          Action = "submit"
	Cancel          Action = "cancel"
	EraseLetter     Action = "erase letter"
	EraseAll        Action = "erase all"
	NextColumn      Action = "next column"
	PreviousColumn  Action = "previous column"
	FirstColumn     Action = "first column"
	LastColumn      Action = "last column"
	RunStatement    Action = "run statement" // carried out by Neovim
	CancelQuery     Action = "cancel query"
	Quit            Action = "quit"
)

// Binding maps key sequences to an action. Keys use Bubble Tea's names, and
// the keys of a sequence are separated by a space: "ctrl+w h". The first
// sequence is the one shown in hints.
type Binding struct {
	In     []Context
	Keys   []string
	Action Action
	Help   string
}

var (
	// panels are the panes outside the editor.
	panels = []Context{Grid, Waiting, List}
	// lists are the panes with something to move through.
	lists = []Context{List, Grid}
	// moving is where ctrl+w moves between panes.
	moving = []Context{Grid, Waiting, List, Query, Stopped}
)

// Default is the built-in keymap. Treat it as read-only. The status bar shows
// hints in this order and drops the last ones when space runs out.
var Default = []Binding{
	{In: []Context{List}, Keys: []string{"enter"}, Action: Choose, Help: "connect"},
	{In: []Context{Query}, Keys: []string{"enter"}, Action: RunStatement, Help: "run"},
	{In: []Context{Waiting}, Keys: []string{"ctrl+c"}, Action: CancelQuery, Help: "cancel"},
	{In: []Context{Query}, Keys: []string{"ctrl+c"}, Action: CancelQuery},
	{In: []Context{Grid}, Keys: []string{"l", "right"}, Action: NextColumn},
	{In: []Context{Grid}, Keys: []string{"h", "left"}, Action: PreviousColumn},
	{In: []Context{Grid}, Keys: []string{"0", "^"}, Action: FirstColumn},
	{In: []Context{Grid}, Keys: []string{"$"}, Action: LastColumn},
	{In: lists, Keys: []string{"j", "down", "ctrl+n"}, Action: SelectNext},
	{In: lists, Keys: []string{"k", "up", "ctrl+p"}, Action: SelectPrevious},
	{In: lists, Keys: []string{"g g", "home"}, Action: SelectFirst},
	{In: lists, Keys: []string{"G", "end"}, Action: SelectLast},
	{In: lists, Keys: []string{"ctrl+d"}, Action: SelectPageDown},
	{In: lists, Keys: []string{"ctrl+u"}, Action: SelectPageUp},
	{In: []Context{Prompt}, Keys: []string{"enter"}, Action: Submit, Help: "connect"},
	{In: []Context{Prompt}, Keys: []string{"esc", "ctrl+c"}, Action: Cancel, Help: "cancel"},
	{In: []Context{Prompt}, Keys: []string{"backspace", "ctrl+h"}, Action: EraseLetter},
	{In: []Context{Prompt}, Keys: []string{"ctrl+u", "ctrl+w"}, Action: EraseAll},
	{In: moving, Keys: []string{"ctrl+w h", "ctrl+w ctrl+h", "ctrl+w left"}, Action: FocusLeft, Help: "move"},
	{In: moving, Keys: []string{"ctrl+w j", "ctrl+w ctrl+j", "ctrl+w down"}, Action: FocusDown, Help: "move"},
	{In: moving, Keys: []string{"ctrl+w k", "ctrl+w ctrl+k", "ctrl+w up"}, Action: FocusUp, Help: "move"},
	{In: moving, Keys: []string{"ctrl+w l", "ctrl+w ctrl+l", "ctrl+w right"}, Action: FocusRight, Help: "move"},
	{In: moving, Keys: []string{"ctrl+w p", "ctrl+w ctrl+p"}, Action: FocusPrevious, Help: "move"},
	{In: panels, Keys: []string{"ctrl+w o", "ctrl+w ctrl+o"}, Action: ToggleZoom, Help: "zoom"},
	{In: panels, Keys: []string{"ctrl+w q"}, Action: HidePane, Help: "hide"},
	{In: panels, Keys: []string{":"}, Action: OpenCommandLine},
	{In: []Context{Stopped}, Keys: []string{"enter"}, Action: RestartEditor, Help: "restart"},
	{In: []Context{Grid, Waiting, List, Prompt, Stopped}, Keys: []string{"ctrl+q"}, Action: Quit, Help: "quit"},
	{In: []Context{List}, Keys: []string{"ctrl+l"}, Action: Refresh, Help: "refresh names"},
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
	return slices.Contains(b.In, in)
}
