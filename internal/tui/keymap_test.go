package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/keymap"
)

// What people write in the config has to be what the terminal's keys are called.
func TestWrittenKeysArrive(t *testing.T) {
	for written, key := range map[string]tea.Key{
		"Y":            {Code: 'y', ShiftedCode: 'Y', Text: "Y", Mod: tea.ModShift},
		"ö":            {Code: 'ö', Text: "ö"},
		"space":        {Code: tea.KeySpace, Text: " "},
		"ctrl+space":   {Code: tea.KeySpace, Mod: tea.ModCtrl},
		"ctrl+x":       {Code: 'x', Mod: tea.ModCtrl},
		"alt+ctrl+x":   {Code: 'x', Mod: tea.ModCtrl | tea.ModAlt},
		"shift+tab":    {Code: tea.KeyTab, Mod: tea.ModShift},
		"shift+ctrl+x": {Code: 'x', Mod: tea.ModCtrl | tea.ModShift},
		"tab":          {Code: tea.KeyTab},
		"backspace":    {Code: tea.KeyBackspace},
		"delete":       {Code: tea.KeyDelete},
		"insert":       {Code: tea.KeyInsert},
		"pgup":         {Code: tea.KeyPgUp},
		"pgdown":       {Code: tea.KeyPgDown},
		"f12":          {Code: tea.KeyF12},
		"alt+enter":    {Code: tea.KeyEnter, Mod: tea.ModAlt},
		"ctrl++":       {Code: '+', Mod: tea.ModCtrl},
		"%":            {Code: '%', Text: "%"},
	} {
		bindings, problems := keymap.Change(keymap.Default, map[string][]string{"disconnect": {written}})
		if len(problems) > 0 {
			t.Errorf("%s: %v", written, problems)
			continue
		}
		if got := keymap.Resolve(bindings, keymap.Table, "", key.String()).Action; got != keymap.Disconnect {
			t.Errorf("%s arrives as %q, which does %q", written, key.String(), got)
		}
	}
}

// From the config to Neovim and back, in the real editor and outside it.
func TestOtherKeysEndToEnd(t *testing.T) {
	bindings, problems := keymap.Change(keymap.Default, map[string][]string{"run statement": {"space r"}, "explain statement": {"alt+e"}, "back": {"f5"}, "show whole row": {"w"}})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	fake := &fakeDB{}
	term := openConfigured(t, fake, fakePasswords{"work": "letmein"}, Config{}, func(state *app.State) { state.Keymap = bindings })
	term.typeKeys("\r")
	term.waitForConnection("work")
	term.typeKeys(ctrlW + "l")
	term.typeKeys("iselect secret_thing" + esc)
	term.wait("normal mode again", func(screen string) bool { // or esc and alt+e would arrive as one
		return strings.Contains(screen, "select secret_thing") && strings.Contains(screen, "space r run")
	})
	term.typeKeys("\x1be")
	term.waitFor("Table scan on secret_thing")
	term.typeKeys("\r")
	if fake.saw("run select")("") {
		t.Error("enter still runs it")
	}
	term.typeKeys(" r")
	term.waitFor("hello")
	term.typeKeys(ctrlW + "jw")
	term.waitFor("f5 back")
	term.typeKeys("\x1b[15~")
	term.waitFor("w whole row")
}
