package app

import "flat9.dev/nvsql/internal/keymap"

// neighbours says which pane lies in each direction. A missing entry means
// there is nothing that way.
var neighbours = map[Pane]map[keymap.Action]Pane{
	Sidebar: {keymap.FocusRight: Query},
	Query:   {keymap.FocusLeft: Sidebar, keymap.FocusDown: Results},
	Results: {keymap.FocusLeft: Sidebar, keymap.FocusUp: Query},
}

// jumps says where the direct pane keys lead, from any pane.
var jumps = map[keymap.Action]Pane{
	keymap.JumpSidebar: Sidebar,
	keymap.JumpQuery:   Query,
	keymap.JumpResults: Results,
}

// Update returns the next state and the effects to run. It is pure: state is
// passed by value, so the caller's copy never changes.
func Update(state State, event Event) (State, []Effect) {
	switch event := event.(type) {
	case Resized:
		state.Width, state.Height = event.Width, event.Height
		return state, nil
	case KeyPressed:
		match := keymap.Resolve(keymap.Default, KeyContext(state.Focus), state.PendingKeys, event.Key)
		state.PendingKeys = match.Pending
		return act(state, match.Action)
	}
	return state, nil
}

// KeyContext says which key bindings apply in a pane.
func KeyContext(pane Pane) keymap.Context {
	if pane == Query {
		return keymap.Query
	}
	return keymap.Panel
}

func act(state State, action keymap.Action) (State, []Effect) {
	switch action {
	case keymap.FocusLeft, keymap.FocusDown, keymap.FocusUp, keymap.FocusRight:
		if target, ok := neighbours[state.Focus][action]; ok {
			return focus(state, target), nil
		}
	case keymap.JumpSidebar, keymap.JumpQuery, keymap.JumpResults:
		if target := jumps[action]; target != state.Focus {
			return focus(state, target), nil
		}
	case keymap.ToggleZoom:
		state.Zoomed = !state.Zoomed
	case keymap.HidePane:
		return focus(setHidden(state, state.Focus, true), Query), nil
	case keymap.Quit:
		return state, []Effect{Exit{}}
	}
	return state, nil
}

// focus moves to a pane, showing it if it was hidden and ending any zoom.
func focus(state State, pane Pane) State {
	state = setHidden(state, pane, false)
	state.Focus, state.Zoomed = pane, false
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
