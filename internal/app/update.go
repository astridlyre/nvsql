package app

import (
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/vimkey"
)

// neighbours says which pane lies in each direction. A missing entry means
// there is nothing that way.
var neighbours = map[Pane]map[keymap.Action]Pane{
	Sidebar: {keymap.FocusRight: Query},
	Query:   {keymap.FocusLeft: Sidebar, keymap.FocusDown: Results},
	Results: {keymap.FocusLeft: Sidebar, keymap.FocusUp: Query},
}

// splitDirections names the moves the way Neovim reports its splits.
var splitDirections = map[keymap.Action]string{
	keymap.FocusLeft:  "h",
	keymap.FocusDown:  "j",
	keymap.FocusUp:    "k",
	keymap.FocusRight: "l",
}

// commandModes are the Neovim modes in which ctrl+w is a window command. In
// all others it belongs to the text being typed.
var commandModes = []string{"normal", "visual", "visual_select"}

// openCommandLine works from any mode: it returns to normal mode first.
const openCommandLine = `<C-\><C-n>:`

// Update returns the next state and the effects to run. It is pure: state is
// passed by value, so the caller's copy never changes.
func Update(state State, event Event) (State, []Effect) {
	state, effects := handle(state, event)
	state, sizing := fitEditor(state)
	return state, append(effects, sizing...)
}

func handle(state State, event Event) (State, []Effect) {
	switch event := event.(type) {
	case Resized:
		state.Width, state.Height = event.Width, event.Height
	case KeyPressed:
		return pressKey(state, event.Key)
	case Pasted:
		if editorHasFocus(state) {
			return state, []Effect{PasteText(event)}
		}
	case EditorRedrew:
		if state.Editor.Status == EditorRunning { // a late frame may follow the exit
			state.Editor.Screen = state.Editor.Screen.Apply(event.Changes)
		}
	case EditorSplitsChanged:
		state.Editor.Splits = event.Directions
	case EditorExited:
		if event.Problem == "" {
			return state, []Effect{Exit{}}
		}
		state.Editor.Status, state.Editor.Problem = EditorStopped, event.Problem
	}
	return state, nil
}

// fitEditor keeps Neovim's size in step with the space inside its frame, and
// starts Neovim once there is any. While its pane is out of sight Neovim keeps
// the size it had.
func fitEditor(state State) (State, []Effect) {
	size, visible := editorSize(state)
	if !visible || size == state.Editor.Size && state.Editor.Status != EditorIdle {
		return state, nil
	}
	switch state.Editor.Status {
	case EditorIdle:
		state.Editor.Status, state.Editor.Size = EditorRunning, size
		return state, []Effect{StartEditor{Size: size}}
	case EditorRunning:
		state.Editor.Size = size
		return state, []Effect{ResizeEditor{Size: size}}
	case EditorStopped:
	}
	return state, nil
}

func editorSize(state State) (Size, bool) {
	for _, region := range Layout(state) {
		if inside := region.Inside(); region.Pane == Query && inside.Width > 0 && inside.Height > 0 {
			return Size{Width: inside.Width, Height: inside.Height}, true
		}
	}
	return Size{}, false
}

func pressKey(state State, key string) (State, []Effect) {
	typed := []string{key}
	if state.PendingKeys != "" {
		typed = append(strings.Split(state.PendingKeys, " "), key)
	}
	match := keymap.Resolve(keymap.Default, KeyContext(state), state.PendingKeys, key)
	state.PendingKeys = match.Pending

	switch {
	case match.Pending != "":
		return state, nil
	case editorHasFocus(state) && (match.Action == "" || slices.Contains(state.Editor.Splits, splitDirections[match.Action])):
		return state, sendKeys(typed)
	}
	return act(state, match.Action)
}

// sendKeys passes keys on to Neovim, leaving out any it has no name for.
func sendKeys(typed []string) []Effect {
	var keys strings.Builder
	for _, key := range typed {
		keys.WriteString(vimkey.Notation(key))
	}
	if keys.Len() == 0 {
		return nil
	}
	return []Effect{SendKeys{Keys: keys.String()}}
}

func editorHasFocus(state State) bool {
	return state.Focus == Query && state.Editor.Status == EditorRunning
}

// KeyContext says which key bindings apply now.
func KeyContext(state State) keymap.Context {
	switch {
	case state.Focus != Query:
		return keymap.Panel
	case state.Editor.Status != EditorRunning:
		return keymap.Stopped
	case slices.Contains(commandModes, state.Editor.Screen.Mode):
		return keymap.Query
	}
	return keymap.Typing
}

func act(state State, action keymap.Action) (State, []Effect) {
	switch action {
	case keymap.FocusLeft, keymap.FocusDown, keymap.FocusUp, keymap.FocusRight:
		if target, ok := neighbours[state.Focus][action]; ok {
			return focus(state, target), nil
		}
	case keymap.FocusPrevious:
		if state.Previous != "" {
			return focus(state, state.Previous), nil
		}
	case keymap.ToggleZoom:
		state.Zoomed = !state.Zoomed
	case keymap.HidePane:
		return focus(setHidden(state, state.Focus, true), Query), nil
	case keymap.OpenCommandLine:
		if state.Editor.Status == EditorRunning {
			return focus(state, Query), []Effect{SendKeys{Keys: openCommandLine}}
		}
	case keymap.RestartEditor:
		state.Editor = Editor{} // idle, so fitEditor starts it
	case keymap.Quit:
		if state.Editor.Status == EditorRunning {
			// Neovim quits, and we follow, unless there is unsaved text.
			return focus(state, Query), []Effect{SendKeys{Keys: openCommandLine + "qa<CR>"}}
		}
		return state, []Effect{Exit{}}
	}
	return state, nil
}

// focus moves to another pane, showing it if it was hidden, ending any zoom and
// remembering the pane it left.
func focus(state State, pane Pane) State {
	state = setHidden(state, pane, false)
	state.Previous, state.Focus, state.Zoomed = state.Focus, pane, false
	return state
}

// setHidden hides or shows a pane. The query pane is always shown.
func setHidden(state State, pane Pane, hidden bool) State {
	switch pane {
	case Sidebar:
		state.SidebarHidden = hidden
	case Results:
		state.ResultsHidden = hidden
	case Query:
	}
	return state
}
