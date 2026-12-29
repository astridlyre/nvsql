package app

import "time"

// Load is something the user waits for.
type Load string

const (
	LoadingConnection Load = "connection"
	LoadingRetry      Load = "retry" // the pause before we connect again
	LoadingNames      Load = "names" // of tables and so on
	LoadingRows       Load = "rows"
	LoadingDetail     Load = "detail" // indexes or a plan
	LoadingDefinition Load = "definition"
	LoadingExport     Load = "export" // rows on their way to a file
	LoadingOrigins    Load = "origins"
)

// TickInterval is the time between two pictures of the loader.
const TickInterval = 100 * time.Millisecond

// patience is how many ticks go by before a loader shows. Most answers are
// faster, and a flash of it would only be unrest.
const patience = 2

// Wait counts the ticks since a load began. Another ID is another load.
type Wait struct{ ID, Ticks int }

// loads says how to tell whether something is loading, and under which ID.
var loads = map[Load]func(State) (id int, loading bool){
	LoadingConnection: func(s State) (int, bool) {
		return s.Connection.ID, s.Connection.Status == FindingPassword || s.Connection.Status == Connecting
	},
	LoadingRetry: func(s State) (int, bool) {
		return s.Connection.ID, s.Connection.Status == Dropped && s.Connection.Attempt > 0
	},
	LoadingNames: func(s State) (int, bool) { return s.Connection.ID, s.Listing && s.Connection.Status == Connected },
	LoadingRows:  func(s State) (int, bool) { return s.Run.ID, s.Run.active() },
	LoadingDetail: func(s State) (int, bool) {
		return s.Detail.Run.ID, s.Detail.Open && s.Detail.Run.active()
	},
	LoadingExport:     func(s State) (int, bool) { return s.Exporting.ID, s.Exporting.Active },
	LoadingOrigins:    func(s State) (int, bool) { return s.Tracing.ID, s.Tracing.Active },
	LoadingDefinition: func(s State) (int, bool) { return s.Asked.ID, expectsDefinition(s, s.Asked.ID) },
}

// Loader returns the picture to show for a load, counted from 0. It is false
// if there is nothing to wait for, or not for long enough.
func Loader(state State, load Load) (picture int, visible bool) {
	ticks := state.Waits[load].Ticks
	return max(ticks-patience, 0), ticks >= patience
}

// Waited is roughly how long something has been loading.
func Waited(state State, load Load) time.Duration {
	return time.Duration(state.Waits[load].Ticks) * TickInterval
}

// Pause returns how long it is until we connect again, if we will by ourselves.
func Pause(state State) (time.Duration, bool) {
	c := state.Connection
	if c.Status != Dropped || c.Attempt == 0 {
		return 0, false
	}
	return max(retries[c.Attempt-1]-Waited(state, LoadingRetry), 0), true
}

// fitWaits keeps the counts in step with what is loading, and the clock
// running only while there is something to show.
func fitWaits(state State, ticked bool) (State, []Effect) {
	var waits map[Load]Wait
	for load, find := range loads {
		id, loading := find(state)
		if !loading {
			continue
		}
		wait := state.Waits[load]
		switch {
		case wait.ID != id:
			wait = Wait{ID: id}
		case ticked:
			wait.Ticks++
		}
		if waits == nil {
			waits = map[Load]Wait{}
		}
		waits[load] = wait
	}
	state.Waits = waits
	if ticked {
		state.Ticking = false
	}
	if state.Ticking || len(waits) == 0 {
		return state, nil
	}
	state.Ticking = true
	return state, []Effect{Tick{After: TickInterval}}
}
