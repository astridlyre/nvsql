package app

import (
	"reflect"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
)

// A Neovim that is stuck never quits, so there must be a way without it, whatever mode it
// got stuck in.
func TestAStuckNeovim(t *testing.T) {
	for _, mode := range []string{"normal", "insert", "cmdline_normal"} {
		working := browsing()
		working.Focus = Query
		working.Editor.Screen.Mode, working.Editor.Splits = mode, []string{"h", "l"}
		if _, effects := play(working, keys("ctrl+q")); len(only[Exit](effects)) > 0 {
			t.Errorf("%s: quits before anything is wrong", mode)
		}
		stuck, _ := play(working, []Event{EditorSilent{}})
		if KeyContext(stuck) != keymap.Stuck || !strings.Contains(stuck.Notice, "ctrl+q quits") {
			t.Fatalf("%s: %q, %q", mode, KeyContext(stuck), stuck.Notice)
		}
		if _, effects := play(stuck, keys("ctrl+q")); !reflect.DeepEqual(leavers(effects), []Effect{Exit{}}) {
			t.Errorf("%s: quitting: %#v", mode, effects)
		}
		if state, _ := play(stuck, keys("ctrl+w h")); state.Focus != Sidebar {
			t.Errorf("%s: can't leave its pane", mode)
		} else if _, effects := play(state, keys("ctrl+q")); !reflect.DeepEqual(leavers(effects), []Effect{Exit{}}) {
			t.Errorf("%s: quitting from the sidebar: %#v", mode, effects)
		}
		// ctrl+c ends a loop, so it has to get there.
		if _, effects := play(stuck, keys("ctrl+c")); !reflect.DeepEqual(only[SendKeys](effects), []SendKeys{{Keys: "<C-c>"}}) {
			t.Errorf("%s: ctrl+c: %#v", mode, effects)
		}
		// It was only slow.
		answers, _ := play(stuck, []Event{EditorAnswered{}})
		if answers.Editor.Silent || answers.Notice != "" || KeyContext(answers) != KeyContext(working) {
			t.Errorf("%s: %q, %q", mode, KeyContext(answers), answers.Notice)
		}
	}
	other := browsing()
	other.Notice = "Copied."
	if state, _ := play(other, []Event{EditorAnswered{}}); state.Notice != "Copied." {
		t.Errorf("another message is gone: %q", state.Notice)
	}
	open, _ := play(changing(), []Event{EditorSilent{}})
	if state, effects := play(open, keys("ctrl+w h ctrl+q")); state.Confirmation.Leaving != Quitting || len(only[Exit](effects)) > 0 {
		t.Errorf("a transaction goes without a question: %#v", effects)
	}
	for _, after := range [][]Event{{EditorExited{Problem: "crash"}, EditorSilent{}}, {EditorSilent{}, EditorExited{Problem: "crash"}}} {
		if state, _ := play(browsing(), after); state.Editor.Silent {
			t.Errorf("%#v: it is gone", after)
		}
	}
}

// Nobody is there to ask, and what runs belongs into the history.
func TestTerminated(t *testing.T) {
	running := browsing()
	running.HistoryDir, running.Profiles[0].History = "/history", true
	running, _ = play(running, []Event{request})
	open := running
	open.Connection.Transaction = db.OpenTransaction
	asking, _ := play(open, keys("ctrl+w h ctrl+q"))
	if !Asking(asking) {
		t.Fatal("asks nothing")
	}
	for name, state := range map[string]State{"running": running, "in a transaction": open, "asking": asking} {
		ended, effects := play(state, []Event{Terminated{}})
		if kept := only[Remember](effects); len(kept) != 1 || len(only[Exit](effects)) != 1 || kept[0].Entries[0].Outcome != "cancelled" {
			t.Errorf("%s: %#v", name, effects)
		}
		// The terminal can go while we are already leaving.
		if _, effects := play(ended, []Event{Terminated{}}); len(only[Remember](effects)) > 0 {
			t.Errorf("%s: twice in the history: %#v", name, effects)
		}
	}
	if _, effects := play(browsing(), []Event{Terminated{}}); len(only[Remember](effects)) > 0 || len(only[Exit](effects)) != 1 {
		t.Errorf("idle: %#v", effects)
	}
}
