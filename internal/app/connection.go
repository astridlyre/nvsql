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
	// Dropped means that it worked, and that the next query connects again.
	Dropped ConnectionStatus = "dropped"
)

// Connection is the one connection we have or are trying to get.
type Connection struct {
	ID      int // tells the answers to different attempts apart
	Profile int // index into State.Profiles
	Status  ConnectionStatus
	Problem string    // why it failed, or why we ask for a password
	Typed   db.Secret // the password so far, while asking

	Preparing bool // its setup command has yet to do its job
	Reopening bool // it worked before, so what we know of the database stays
	Attempt   int  // counts how often we tried by ourselves; 0 if the user asked
	Next      Next // what the user is waiting to do

	Unverified bool // nobody has checked that this is the right server

	Transaction db.Transaction
	Released    bool // the user has agreed to lose the transaction
	Lost        bool // the connection before this one had a transaction
}

// active says whether there is anything to close or to wait for.
func (c Connection) active() bool {
	return c.Status != Disconnected && c.Status != ConnectionFailed && c.Status != Dropped
}

// familiar says whether we have been in the database, and know what is there.
func (c Connection) familiar() bool {
	return c.Status == Connected || c.Status == Dropped || c.Reopening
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
	if state.Focus == Results && InRecord(state) {
		return moveInRecord(state, move)
	}
	if state.Focus == Results {
		run := shown(&state) // our own copy
		run.Row = move(run.Row, len(run.Result.Rows))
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
	if old.Profile == state.Selected.Profile {
		if old.active() {
			return keepConnection(state), nil
		}
		if old.Status == Dropped {
			return reopen(keepConnection(state), Next{})
		}
	}
	return leave(state, Switching)
}

// switchConnection closes the old connection, if any, and opens the selected one.
func switchConnection(state State) (State, []Effect) {
	profile := state.Selected.Profile
	state, effects := closeSession(state)
	state.Connection = Connection{ID: state.Connection.ID + 1, Profile: profile}
	effects = append(effects, openQueries(state)...)
	state, open := dial(state)
	return state, append(effects, open...)
}

// dial starts a new connection, first of all by finding its password.
func dial(state State) (State, []Effect) {
	profile := currentProfile(state)
	password, known := state.Passwords[profile.Name]
	if profile.Password && !known {
		state.Connection.Status = FindingPassword
		return state, []Effect{FindPassword{ID: state.Connection.ID, Profile: profile.Name}}
	}
	return openWith(state, password)
}

func openWith(state State, password db.Secret) (State, []Effect) {
	c := &state.Connection // our own copy
	c.Status, c.Problem, c.Typed = Connecting, "", db.Secret{}
	c.Preparing = currentProfile(state).Setup.Command != ""
	return state, []Effect{OpenConnection{ID: c.ID, Profile: currentProfile(state), Password: password}}
}

func currentProfile(state State) config.Profile {
	if state.Connection.Profile >= len(state.Profiles) { // the config has none
		return config.Profile{}
	}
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

func setupReady(state State, event SetupReady) State {
	if state.Connection.awaits(event.ID, Connecting) {
		state.Connection.Preparing = false
	}
	return state
}

func connectionOpened(state State, event ConnectionOpened) (State, []Effect) {
	if !state.Connection.awaits(event.ID, Connecting) {
		return state, []Effect{CloseConnection{ID: event.ID}}
	}
	c := state.Connection
	state.Connection = Connection{ID: c.ID, Profile: c.Profile, Status: Connected, Lost: c.Lost, Unverified: event.Unverified}
	state, effects := loadSchema(state)
	effects = append(effects, beat(c.ID))
	if !c.Reopening {
		state, recent := loadRecent(state)
		return state, append(effects, recent...)
	}
	state, more := reopened(state, c.Next)
	return state, append(effects, more...)
}

func connectionRefused(state State, event ConnectionRefused) (State, []Effect) {
	if !state.Connection.awaits(event.ID, Connecting) {
		return state, nil
	}
	state.Connection.Preparing = false
	// Never try a wrong password again by ourselves: it could lock the account.
	if profile := currentProfile(state); event.PasswordRejected && profile.Password {
		state.Connection.Status, state.Connection.Problem = AskingPassword, event.Problem
		state = forgetPassword(state)
		if state.Focus != Sidebar {
			state.Notice = "The password was rejected. Type it in the sidebar."
		}
		return state, nil
	}
	if state.Connection.Reopening {
		return reopenFailed(state, event.Problem)
	}
	if event.PasswordExposed { // MySQL wants to see it because it may be wrong
		state = forgetPassword(state)
	}
	state.Connection.Status, state.Connection.Problem = ConnectionFailed, event.Problem
	return state, nil
}

func forgetPassword(state State) State {
	state.Passwords = maps.Clone(state.Passwords)
	delete(state.Passwords, currentProfile(state).Name)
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
	c := state.Connection
	state.Connection = Connection{ID: c.ID, Profile: c.Profile}
	if c.Reopening {
		state.Connection.Status = Dropped // what we know of the database stays
	}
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
