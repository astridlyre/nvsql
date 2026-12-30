package app

import (
	"reflect"
	"slices"
	"testing"

	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
)

var (
	work    = config.Profile{Name: "work", Adapter: "server", Password: true}
	staging = config.Profile{Name: "staging", Adapter: "server", Password: true}
	local   = config.Profile{Name: "local", Adapter: "file"}
	secret  = db.NewSecret
)

// inSidebar has three connections, with the sidebar focused.
func inSidebar(events ...Event) State {
	state, _ := play(atQuery(work, staging, local), append(keys("ctrl+w h"), events...))
	return state
}

// A setup command comes before the connection, each time anew.
func TestPreparing(t *testing.T) {
	tunnel := local
	tunnel.Setup.Command = "ssh"
	state, _ := play(atQuery(tunnel), keys("ctrl+w h enter"))
	if !state.Connection.Preparing || state.Connection.Status != Connecting {
		t.Fatalf("%+v", state.Connection)
	}
	if after, _ := play(state, []Event{SetupReady{ID: 7}}); !after.Connection.Preparing {
		t.Error("another one was ready")
	}
	for name, events := range map[string][]Event{
		"in order":            {SetupReady{ID: 1}, ConnectionOpened{ID: 1}},
		"the other way round": {ConnectionOpened{ID: 1}, SetupReady{ID: 1}},
		"unheard":             {ConnectionOpened{ID: 1}},
		"not yet":             {SetupReady{ID: 1}},
	} {
		after, _ := play(state, events)
		if after.Connection.Preparing || (after.Connection.Status == Connected) != (name != "not yet") {
			t.Errorf("%s: %+v", name, after.Connection)
		}
	}
	lost, _ := play(state, []Event{SetupReady{ID: 1}, ConnectionOpened{ID: 1}, ConnectionChecked{ID: 1, Problem: "gone"}})
	if again, _, _ := reopenFor(lost, Next{}); !again.Connection.Preparing {
		t.Errorf("again: %+v", again.Connection)
	}
	if state, _ := play(atQuery(local), keys("ctrl+w h enter")); state.Connection.Preparing {
		t.Error("without a command")
	}
}

func TestSelecting(t *testing.T) {
	tests := map[string]int{
		"j": 1, "j j": 2, "j j j j": 2, "down": 1, "ctrl+n": 1,
		"k": 0, "j j k": 1, "j up": 0, "j ctrl+p": 0,
		"G": 2, "end": 2, "G g g": 0, "G home": 0,
		"ctrl+d": 2, "ctrl+d ctrl+u": 0,
		"j g x": 1, // an unfinished sequence does nothing
	}
	for typed, want := range tests {
		if state, _ := play(inSidebar(), keys(typed)); state.Selected.Profile != want {
			t.Errorf("%q selects %d, want %d", typed, state.Selected.Profile, want)
		}
	}
	for typed := range tests {
		if state, effects := play(atQuery(), keys("ctrl+w h "+typed+" enter")); state.Selected.Profile != 0 || effects != nil {
			t.Errorf("%q in an empty list: selected %d, effects %#v", typed, state.Selected.Profile, effects)
		}
	}
}

// Half pages depend on the height of the pane.
func TestSelectingPages(t *testing.T) {
	many := atQuery(make([]config.Profile, 100)...)
	state, _ := play(many, append([]Event{Resized{Width: 80, Height: 24}}, keys("ctrl+w h ctrl+d")...))
	if state.Selected.Profile != 11 { // half of 22 rows
		t.Errorf("selected %d, want 11", state.Selected.Profile)
	}
}

func TestConnecting(t *testing.T) {
	tests := []struct {
		name       string
		start      State
		events     []Event
		want       []Effect
		wantStatus ConnectionStatus
	}{
		{name: "looks for the password first", events: keys("enter"),
			want: []Effect{FindPassword{ID: 1, Profile: "work"}}, wantStatus: FindingPassword},
		{name: "connects with the stored password", events: append(keys("enter"), PasswordFound{ID: 1, Password: secret("s3")}),
			want: []Effect{FindPassword{ID: 1, Profile: "work"}, OpenConnection{ID: 1, Profile: work, Password: secret("s3")}}, wantStatus: Connecting},
		{name: "needs no password for some databases", events: keys("G enter"),
			want: []Effect{OpenConnection{ID: 1, Profile: local}}, wantStatus: Connecting},
		{name: "succeeds", events: append(keys("G enter"), ConnectionOpened{ID: 1}),
			want: []Effect{OpenConnection{ID: 1, Profile: local}, LoadSchema{Connection: 1}}, wantStatus: Connected},
		{name: "enter on the open connection keeps it", events: append(keys("G enter"), ConnectionOpened{ID: 1}, KeyPressed{Key: "enter"}),
			want: []Effect{OpenConnection{ID: 1, Profile: local}, LoadSchema{Connection: 1}}, wantStatus: Connected},
		{name: "enter while it is connecting changes nothing", events: keys("G enter enter"),
			want: []Effect{OpenConnection{ID: 1, Profile: local}}, wantStatus: Connecting},
		{name: "enter after a failure tries again", events: append(keys("G enter"), ConnectionRefused{ID: 1, Problem: "x"}, KeyPressed{Key: "enter"}),
			want: []Effect{OpenConnection{ID: 1, Profile: local}, OpenConnection{ID: 2, Profile: local}}, wantStatus: Connecting},

		// Staying on the old database without noticing would be dangerous.
		{name: "choosing another one closes the first at once", events: append(append(keys("G enter"), ConnectionOpened{ID: 1}), keys("- k enter")...),
			want: []Effect{OpenConnection{ID: 1, Profile: local}, LoadSchema{Connection: 1}, CloseConnection{ID: 1}, FindPassword{ID: 2, Profile: "staging"}}, wantStatus: FindingPassword},
		{name: "a connection nobody waits for any more is closed", events: append(keys("G enter k enter"), ConnectionOpened{ID: 1}),
			want: []Effect{OpenConnection{ID: 1, Profile: local}, CloseConnection{ID: 1}, FindPassword{ID: 2, Profile: "staging"}, CloseConnection{ID: 1}}, wantStatus: FindingPassword},
		{name: "late answers to old questions are ignored", events: append(keys("enter j enter"),
			PasswordFound{ID: 1, Password: secret("wrong one")}, PasswordMissing{ID: 1}, ConnectionRefused{ID: 1, Problem: "late"}),
			want: []Effect{FindPassword{ID: 1, Profile: "work"}, CloseConnection{ID: 1}, FindPassword{ID: 2, Profile: "staging"}}, wantStatus: FindingPassword},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state, effects := play(inSidebar(), tt.events)
			if !reflect.DeepEqual(effects, tt.want) {
				t.Errorf("effects = %+v\nwant %+v", effects, tt.want)
			}
			if state.Connection.Status != tt.wantStatus {
				t.Errorf("status = %q, want %q", state.Connection.Status, tt.wantStatus)
			}
		})
	}
}

func TestAskingForThePassword(t *testing.T) {
	asking := inSidebar(append(keys("enter"), PasswordMissing{ID: 1, Problem: "no keyring"})...)
	if got := asking.Connection; got.Status != AskingPassword || got.Problem != "no keyring" {
		t.Fatalf("connection = %+v", got)
	}
	open := func(password string) []Effect {
		return []Effect{OpenConnection{ID: 1, Profile: work, Password: secret(password)}}
	}
	tests := []struct {
		name   string
		events []Event
		want   []Effect
	}{
		{name: "typed", events: keys("j k q : space G enter"), want: open("jkq: G")},
		{name: "letters outside ASCII", events: keys("é 日 enter"), want: open("é日")},
		{name: "keys that type nothing", events: keys("a left f1 tab b enter"), want: open("ab")},
		{name: "erase one letter", events: keys("a 日 backspace b enter"), want: open("ab")},
		{name: "erase with nothing left", events: keys("backspace a enter"), want: open("a")},
		{name: "erase all", events: keys("a b ctrl+u c enter"), want: open("c")},
		{name: "pasted, with the newline that copying often adds", events: append([]Event{Pasted{Text: "p@ss word\r\n"}}, keys("enter")...), want: open("p@ss word")},
		{name: "none", events: keys("enter"), want: open("")},
		{name: "a cancelled attempt stays cancelled", events: append(keys("a esc"), PasswordFound{ID: 1, Password: secret("x")}, PasswordMissing{ID: 1}, ConnectionRefused{ID: 1, PasswordRejected: true})},
		{name: "cancelled", events: keys("a esc enter"), want: []Effect{FindPassword{ID: 2, Profile: "work"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state, effects := play(asking, tt.events)
			if !reflect.DeepEqual(effects, tt.want) {
				t.Errorf("effects = %+v\nwant %+v", effects, tt.want)
			}
			if state.Connection.Typed.Reveal() != "" {
				t.Error("the typed password is still around")
			}
		})
	}
}

// The prompt can appear while the user types SQL. It must not take those keys,
// and the editor must not take the password.
func TestThePromptOnlyTakesKeysWhenFocused(t *testing.T) {
	editor := editing(t)
	editor.Profiles = []config.Profile{work}
	state, _ := play(editor, append(keys("ctrl+w h enter ctrl+w l"), PasswordMissing{ID: 1}))
	if _, effects := play(state, keys("x")); !reflect.DeepEqual(effects, []Effect{SendKeys{Keys: "x"}}) {
		t.Errorf("effects = %#v", effects)
	}
	state, effects := play(state, append(keys("ctrl+w h x"), Pasted{Text: "y"}))
	if effects != nil || state.Connection.Typed.Reveal() != "xy" {
		t.Errorf("effects = %#v, typed %q", effects, state.Connection.Typed.Reveal())
	}
}

func TestTypedPasswordsLastForTheSession(t *testing.T) {
	typed := inSidebar(append(append(keys("enter"), PasswordMissing{ID: 1}), keys("p w enter")...)...)

	opened, _ := play(typed, []Event{ConnectionOpened{ID: 1}})
	_, effects := play(opened, keys("- j enter k enter"))
	want := OpenConnection{ID: 3, Profile: work, Password: secret("pw")}
	if last := effects[len(effects)-1]; !reflect.DeepEqual(last, want) {
		t.Errorf("coming back: %+v, want %+v", last, want)
	}

	// A wrong one is asked for again, not reused forever.
	rejected, effects := play(typed, []Event{ConnectionRefused{ID: 1, Problem: "access denied", PasswordRejected: true}})
	if effects != nil || rejected.Connection.Status != AskingPassword || rejected.Connection.Problem != "access denied" {
		t.Errorf("after a rejection: %+v, effects %+v", rejected.Connection, effects)
	}
	if _, kept := rejected.Passwords["work"]; kept {
		t.Error("the rejected password was kept")
	}
	if _, was := typed.Passwords["work"]; !was {
		t.Error("the old state was changed")
	}

	// Other failures say nothing about the password.
	failed, _ := play(typed, []Event{ConnectionRefused{ID: 1, Problem: "refused"}})
	if _, effects := play(failed, keys("enter")); !reflect.DeepEqual(effects, []Effect{OpenConnection{ID: 2, Profile: work, Password: secret("pw")}}) {
		t.Errorf("retry: %+v", effects)
	}
}

// A server may ask for the whole password because the one we have is wrong. As we don't
// send it, nobody tells us, so the user has to be able to type another.
func TestExposedPasswordIsForgotten(t *testing.T) {
	exposed := ConnectionRefused{ID: 1, Problem: "not encrypted", PasswordExposed: true}
	state := inSidebar(append(keys("enter"), PasswordMissing{ID: 1}, KeyPressed{Key: "x", Text: "x"}, KeyPressed{Key: "enter"}, exposed)...)
	if c := state.Connection; c.Status != ConnectionFailed || c.Problem != "not encrypted" {
		t.Errorf("connection = %+v", c)
	}
	if _, effects := play(state, keys("enter")); !slices.Contains(effects, Effect(FindPassword{ID: 2, Profile: state.Profiles[state.Connection.Profile].Name})) {
		t.Errorf("the next attempt does %v", effects)
	}

	// Once it has worked it is right, and a server that forgot it changes nothing.
	state = inSidebar(append(keys("enter"), PasswordMissing{ID: 1}, KeyPressed{Key: "x", Text: "x"}, KeyPressed{Key: "enter"}, ConnectionOpened{ID: 1})...)
	state.Connection.Reopening, state.Connection.Status = true, Connecting
	state, _ = update(state, exposed)
	if len(state.Passwords) != 1 {
		t.Error("forgets a password that works")
	}
}

func TestStoredPasswordRejected(t *testing.T) {
	state := inSidebar(append(keys("enter"), PasswordFound{ID: 1, Password: secret("old")}, ConnectionRefused{ID: 1, Problem: "denied", PasswordRejected: true})...)
	if state.Connection.Status != AskingPassword {
		t.Errorf("status = %q, want to be asked", state.Connection.Status)
	}
	// A database without passwords can't ask for one.
	state = inSidebar(append(keys("G enter"), ConnectionRefused{ID: 1, Problem: "denied", PasswordRejected: true})...)
	if state.Connection.Status != ConnectionFailed {
		t.Errorf("status = %q, want failed", state.Connection.Status)
	}
}

func TestSidebarKeyContext(t *testing.T) {
	asking := inSidebar(append(keys("enter"), PasswordMissing{ID: 1})...)
	if got := KeyContext(inSidebar()); got != keymap.List {
		t.Errorf("list: %q", got)
	}
	if got := KeyContext(asking); got != keymap.Prompt {
		t.Errorf("prompt: %q", got)
	}
	if _, effects := play(asking, keys("ctrl+q")); !reflect.DeepEqual(effects, []Effect{Exit{}}) {
		t.Errorf("ctrl+q while asking: %#v", effects)
	}
}
