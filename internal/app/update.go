package app

// Update returns the next state and the effects to run. It is pure: state is
// passed by value, so the caller's copy never changes.
func Update(state State, event Event) (State, []Effect) {
	switch event := event.(type) {
	case Resize:
		state.Width, state.Height = event.Width, event.Height
		return state, nil
	case Quit:
		return state, []Effect{Exit{}}
	}
	return state, nil
}
