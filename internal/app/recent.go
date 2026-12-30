package app

import (
	"slices"

	"flat9.dev/nvsql/internal/complete"
)

const (
	// mostRecent is how many tables count as used recently.
	mostRecent = 50
	// recentText is how much of a history we read for them, in bytes.
	recentText = 256 << 10
)

// loadRecent asks which tables were used in earlier sessions, if there is a
// history.
func loadRecent(state State) (State, []Effect) {
	state.Recent = nil
	if lists[PastRuns].off(state) != "" {
		return state, nil
	}
	return state, []Effect{LoadRecent{Connection: state.Connection.ID, Path: historyPath(state)}}
}

// recentLoaded puts them behind those of this session.
func recentLoaded(state State, event RecentLoaded) State {
	if state.Connection.awaits(event.Connection, Connected) {
		state.Recent = latest(state.Recent, tablesOf(state, event.Entries))
	}
	return state
}

// noteTables keeps the tables of what goes into the history, so that without one there
// is nothing to note.
func noteTables(before, state State, remembered []Effect) State {
	for _, effect := range remembered {
		if remember, ok := effect.(Remember); ok {
			state.Recent = latest(tablesOf(before, remember.Entries), state.Recent)
		}
	}
	return state
}

// tablesOf returns the tables of the last entries, the latest first.
func tablesOf(state State, entries []Entry) []complete.Name {
	syntax := currentProfile(state).Syntax
	var names []complete.Name
	read := 0
	for _, entry := range slices.Backward(entries) {
		if read += len(entry.Statement); read > recentText || len(names) >= mostRecent {
			break
		}
		names = latest(names, complete.Tables(entry.Statement, entry.Database, syntax))
	}
	return names
}

// latest joins two lists. The first has what was used last.
func latest(names, before []complete.Name) []complete.Name {
	joined := slices.Clone(names)
	for _, name := range before {
		if len(joined) >= mostRecent {
			break
		}
		if !slices.Contains(joined, name) {
			joined = append(joined, name)
		}
	}
	return joined
}
