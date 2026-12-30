// Package app is the pure core of nvsql: state, events, effects and the
// function that ties them together.
package app

import (
	"flat9.dev/nvsql/internal/complete"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/screen"
	"flat9.dev/nvsql/internal/theme"
)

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

	Theme  theme.Theme
	Keymap []keymap.Binding // nil means the default one

	Focus         Pane
	Previous      Pane // the pane focused before this one, empty at the start
	Zoomed        bool // the focused pane fills the screen
	SidebarHidden bool
	ResultsHidden bool
	lines         lines  // so that they aren't made again for each key
	Exited        bool   // we are quitting, and nothing changes that
	Keys          bool   // the page with all keys is open
	PendingKeys   string // an unfinished key sequence, such as "ctrl+w"

	Editor Editor

	ConfigPath string // where to add connections, for the empty list
	Profiles   []config.Profile
	Selected   Node          // the line of the sidebar the keys act on
	Opened     map[Node]bool // the nodes the user opened or closed
	SidebarTop int           // the first line in sight
	Choice     Choice
	Connection Connection
	Passwords  map[string]db.Secret // typed in this session, by profile name

	Schema  db.Schema       // of the current connection; empty until it is loaded
	Listing bool            // it is being loaded
	Recent  []complete.Name // the tables used last on this connection, the latest first

	QueryDir   string // where each connection's queries are kept
	HistoryDir string // and what ran on it
	SavedDir   string // and the queries saved for it
	Run        Run
	Behind     []Run // what a look into a table covers: the user's own result, then other looks
	Batch      Batch // of which Run is one, if there is any
	Runs       int   // so far; the number is the ID of the last
	Detail     Detail
	Record     Record // of either
	Search     Search
	Asked      Question
	Reader     Pane   // where the definition was opened that Neovim shows
	Notice     string // shown until the next key press

	PromptForMutations bool // ask before running what may change something
	Confirmation       Confirmation

	Saving    Saving    // the prompt for the name of a file
	Exporting Exporting // the last export
	Planning  Planning  // the last plan
	Tracing   Tracing   // the last question where columns are from
	Moved     int       // the last run that may have changed what names mean
	Questions int       // about files and columns so far; the number is the ID of the last

	Waits   map[Load]Wait // for what is loading
	Ticking bool          // a Tick is on its way
}

// EditorStatus says whether Neovim is there to talk to.
type EditorStatus string

const (
	EditorIdle    EditorStatus = "" // starts as soon as its pane has a size
	EditorRunning EditorStatus = "running"
	EditorStopped EditorStatus = "stopped"
)

// Editor is what we know about the embedded Neovim.
type Editor struct {
	Status  EditorStatus
	Problem string // why it stopped
	Size    Size   // the size we last asked for
	Screen  screen.Screen
	Palette bool     // draw it in palette colours
	Reading bool     // in the tab with a definition, where nothing can be typed or run
	Silent  bool     // it doesn't answer, so it can't be asked to quit either
	Splits  []string // directions, out of h, j, k and l, that lead to another split
}

// Size is measured in cells.
type Size struct{ Width, Height int }

// New returns the state the app starts in.
func New(profiles ...config.Profile) State {
	return State{Focus: Sidebar, Previous: Query, ResultsHidden: true, Profiles: profiles}
}

// Bindings are the keys in force.
func Bindings(state State) []keymap.Binding {
	if state.Keymap == nil {
		return keymap.Default
	}
	return state.Keymap
}
