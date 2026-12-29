// Package app is the pure core of nvsql: state, events, effects and the
// function that ties them together.
package app

// Pane is one of the areas of the screen.
type Pane string

const (
	Sidebar Pane = "sidebar"
	Query   Pane = "query"
	Results Pane = "results"
)

// State is everything needed to draw the app.
type State struct {
	Width  int
	Height int

	Focus         Pane
	Previous      Pane // the pane focused before this one, empty at the start
	Zoomed        bool // the focused pane fills the screen
	SidebarHidden bool
	ResultsHidden bool
	PendingKeys   string // an unfinished key sequence, such as "ctrl+w"
}

// New returns the state the app starts in.
func New() State {
	return State{Focus: Query, ResultsHidden: true}
}
