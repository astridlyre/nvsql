package app

import (
	"maps"
	"strings"
	"unicode/utf8"

	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
)

// ConnectionStatus says how far connecting has come.
type ConnectionStatus string

const (
	Disconnected     ConnectionStatus = ""
	FindingPassword  ConnectionStatus = "finding password"
	AskingPassword   ConnectionStatus = "asking password"
	Connecting       ConnectionStatus = "connecting"
	Connected        ConnectionStatus = "connected"
	ConnectionFailed ConnectionStatus = "failed"
)

// Connection is the one connection we have or are trying to get.
type Connection struct {
	ID      int // tells the answers to different attempts apart
	Profile int // index into State.Profiles
	Status  ConnectionStatus
	Problem string    // why it failed, or why we ask for a password
	Typed   db.Secret // the password so far, while asking
}

// active says whether there is anything to close or to wait for.
func (c Connection) active() bool {
	return c.Status != Disconnected && c.Status != ConnectionFailed
}

// awaits says whether an answer belongs to what we are doing now, and is not a
// late one to an attempt we gave up.
func (c Connection) awaits(id int, status ConnectionStatus) bool {
	return c.ID == id && c.Status == status
}

// selections says where each action moves the selection. The result may lie
// outside the list.
var selections = map[keymap.Action]func(at, last, page int) int{
	keymap.SelectNext:     func(at, _, _ int) int { return at + 1 },
	keymap.SelectPrevious: func(at, _, _ int) int { return at - 1 },
	keymap.SelectFirst:    func(_, _, _ int) int { return 0 },
	keymap.SelectLast:     func(_, last, _ int) int { return last },
	keymap.SelectPageDown: func(at, _, page int) int { return at + page },
	keymap.SelectPageUp:   func(at, _, page int) int { return at - page },
}

// moveSelection moves through the list in the focused pane.
func moveSelection(state State, action keymap.Action) State {
	inside, visible := insideOf(state, state.Focus)
	move := func(at, count int) int {
		page := count
		if visible {
			page = max(inside.Height/2, 1)
		}
		return clamp(selections[action](at, count-1, page), count-1)
	}
	if state.Focus == Results {
		run := shown(&state) // our own copy
		rows, _ := run.extent(inside.Width)
		run.Row = move(run.Row, rows)
		return state
	}
	if rows := Tree(state); len(rows) > 0 {
		state.Selected = rows[move(SelectedRow(state, rows), len(rows))].Node
	}
	return state
}

// connect opens the selected connection. The old one is closed first, rather
// than once the new one works: nobody should run a query on the old database
// thinking it is the new one.
func connect(state State) (State, []Effect) {
	if len(state.Profiles) == 0 {
		return state, nil
	}
	old := state.Connection
	if old.active() && old.Profile == state.Selected.Profile {
		return state, nil
	}
	var effects []Effect
	if old.active() {
		effects = append(effects, CloseConnection{ID: old.ID})
	}
	if state.Run.active() { // closing the connection ends it
		state.Run.Status = Cancelled
	}

	profile := state.Profiles[state.Selected.Profile]
	state.Connection = Connection{ID: old.ID + 1, Profile: state.Selected.Profile}
	state.Schema, state.Detail.Open = db.Schema{}, false
	effects = append(effects, openQueries(state)...)
	password, known := state.Passwords[profile.Name]
	if profile.Password && !known {
		state.Connection.Status = FindingPassword
		return state, append(effects, FindPassword{ID: state.Connection.ID, Profile: profile.Name})
	}
	state, open := openWith(state, password)
	return state, append(effects, open...)
}

func openWith(state State, password db.Secret) (State, []Effect) {
	c := state.Connection
	state.Connection = Connection{ID: c.ID, Profile: c.Profile, Status: Connecting}
	return state, []Effect{OpenConnection{ID: c.ID, Profile: currentProfile(state), Password: password}}
}

func currentProfile(state State) config.Profile {
	return state.Profiles[state.Connection.Profile]
}

func passwordFound(state State, event PasswordFound) (State, []Effect) {
	if !state.Connection.awaits(event.ID, FindingPassword) {
		return state, nil
	}
	return openWith(state, event.Password)
}

func passwordMissing(state State, event PasswordMissing) State {
	if state.Connection.awaits(event.ID, FindingPassword) {
		state.Connection.Status, state.Connection.Problem = AskingPassword, event.Problem
	}
	return state
}

func connectionOpened(state State, event ConnectionOpened) (State, []Effect) {
	if !state.Connection.awaits(event.ID, Connecting) {
		return state, []Effect{CloseConnection(event)}
	}
	state.Connection.Status = Connected
	return state, loadSchema(state)
}

func connectionRefused(state State, event ConnectionRefused) State {
	if !state.Connection.awaits(event.ID, Connecting) {
		return state
	}
	state.Connection.Status, state.Connection.Problem = ConnectionFailed, event.Problem
	if profile := currentProfile(state); event.PasswordRejected && profile.Password {
		state.Connection.Status = AskingPassword
		state.Passwords = maps.Clone(state.Passwords)
		delete(state.Passwords, profile.Name)
	}
	return state
}

// submitPassword connects with the typed password, and remembers it until
// nvsql ends.
func submitPassword(state State) (State, []Effect) {
	passwords := map[string]db.Secret{}
	maps.Copy(passwords, state.Passwords)
	passwords[currentProfile(state).Name] = state.Connection.Typed
	state.Passwords = passwords
	return openWith(state, state.Connection.Typed)
}

func cancelPassword(state State) State {
	state.Connection = Connection{ID: state.Connection.ID, Profile: state.Connection.Profile}
	return state
}

func typePassword(state State, text string) State {
	state.Connection.Typed = db.NewSecret(state.Connection.Typed.Reveal() + text)
	return state
}

func pastePassword(state State, text string) State {
	return typePassword(state, strings.TrimRight(text, "\r\n"))
}

func eraseLetter(state State) State {
	text := state.Connection.Typed.Reveal()
	_, size := utf8.DecodeLastRuneInString(text)
	state.Connection.Typed = db.NewSecret(text[:len(text)-size])
	return state
}
