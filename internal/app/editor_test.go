package app

import (
	"reflect"
	"testing"

	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/screen"
)

// editing is an app on an 80x24 terminal with Neovim running in normal mode.
func editing(t *testing.T) State {
	t.Helper()
	state, effects := play(atQuery(), []Event{Resized{Width: 80, Height: 24}, mode("normal")})
	if len(effects) != 1 {
		t.Fatalf("effects at the start = %#v, want only StartEditor", effects)
	}
	if _, ok := effects[0].(StartEditor); !ok || state.Editor.Status != EditorRunning {
		t.Fatalf("Neovim did not start: %#v, status %q", effects, state.Editor.Status)
	}
	return state
}

func mode(name string) Event {
	return EditorRedrew{Changes: []screen.Change{screen.ChangeMode{Name: name}}}
}

func TestKeysReachTheEditor(t *testing.T) {
	const commandLine = `<C-\><C-n>:`
	send := func(keys ...string) []Effect {
		var effects []Effect
		for _, k := range keys {
			effects = append(effects, SendKeys{Keys: k})
		}
		return effects
	}
	tests := []struct {
		name      string
		before    []Event
		keys      string
		want      []Effect
		wantFocus Pane
	}{
		{name: "plain keys in order", keys: "d d space < enter", want: send("d", "d", "<Space>", "<lt>", "<CR>"), wantFocus: Query},
		{name: "quit keys belong to Neovim", keys: "q ctrl+q ctrl+c", want: send("q", "<C-q>", "<C-c>"), wantFocus: Query},
		{name: "ctrl+w commands we don't use arrive whole", keys: "ctrl+w s", want: send("<C-w>s"), wantFocus: Query},
		{name: "keys Neovim can't name are dropped", keys: "capslock", wantFocus: Query},

		{name: "ctrl+w moves panes in normal mode", keys: "ctrl+w h", wantFocus: Sidebar},
		{name: "and in visual mode", before: []Event{mode("visual")}, keys: "ctrl+w j", wantFocus: Results},
		{name: "but is a plain key in insert mode", before: []Event{mode("insert")}, keys: "ctrl+w h", want: send("<C-w>", "h"), wantFocus: Query},
		{name: "and on the command line", before: []Event{mode("cmdline_normal")}, keys: "ctrl+w h", want: send("<C-w>", "h"), wantFocus: Query},

		{name: "moves between splits first", before: []Event{EditorSplitsChanged{Directions: []string{"h"}}}, keys: "ctrl+w h", want: send("<C-w>h"), wantFocus: Query},
		{name: "and leaves at the edge", before: []Event{EditorSplitsChanged{Directions: []string{"h"}}}, keys: "ctrl+w j", wantFocus: Results},
		{name: "splits can go away", before: []Event{EditorSplitsChanged{Directions: []string{"h"}}, EditorSplitsChanged{}}, keys: "ctrl+w h", wantFocus: Sidebar},
		{name: "splits don't matter from another pane", before: append(keys("ctrl+w h"), EditorSplitsChanged{Directions: []string{"l"}}), keys: "ctrl+w l", wantFocus: Query},

		{name: "keys in the sidebar stay there", keys: "ctrl+w h d d", wantFocus: Sidebar},
		{name: "colon in the sidebar opens the command line", keys: "ctrl+w h : q", want: send(commandLine, "q"), wantFocus: Query},
		{name: "quitting from the sidebar lets Neovim object to unsaved work", keys: "ctrl+w h ctrl+q", want: send(commandLine + "qa<CR>"), wantFocus: Query},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, _ := play(editing(t), tt.before)
			state, effects := play(start, keys(tt.keys))
			// Opening the drawer also resizes the editor; that has its own test.
			effects = withoutResizes(effects)
			if !reflect.DeepEqual(effects, tt.want) {
				t.Errorf("effects = %#v\nwant %#v", effects, tt.want)
			}
			if state.Focus != tt.wantFocus {
				t.Errorf("focus = %s, want %s", state.Focus, tt.wantFocus)
			}
		})
	}
}

func withoutResizes(effects []Effect) []Effect {
	var rest []Effect
	for _, effect := range effects {
		if _, ok := effect.(ResizeEditor); !ok {
			rest = append(rest, effect)
		}
	}
	return rest
}

// However the user moves around, Neovim's size must match the space inside its
// frame, and it must hear about a size only when it changes.
func TestEditorSizeFollowsTheLayout(t *testing.T) {
	events := []Event{Resized{Width: 80, Height: 24}, mode("normal")}
	for _, script := range []string{
		"ctrl+w j", "ctrl+w q", "ctrl+w h", "ctrl+w q", "ctrl+w h", "ctrl+w o", "ctrl+w o", "ctrl+w l", "x y z",
	} {
		events = append(events, keys(script)...)
		events = append(events, Resized{Width: 50, Height: 9}, Resized{Width: 200, Height: 60}, Resized{Width: 200, Height: 60})
	}

	state := atQuery()
	var told Size
	for _, event := range events {
		var effects []Effect
		state, effects = Update(state, event)
		for _, effect := range effects {
			switch effect := effect.(type) {
			case StartEditor:
				told = effect.Size
			case ResizeEditor:
				if effect.Size == told {
					t.Fatalf("after %#v: told size %v twice", event, told)
				}
				told = effect.Size
			case Tick, Copy, Exit, SendKeys, PasteText, FindPassword, OpenConnection, CloseConnection, OpenQueries, RunQuery, CancelQuery, LoadSchema, Inspect, ShowDefinition, OfferCompletions,
				CountRows, ListFolders, CheckFile, Export, CancelExport, CheckConnection, Later, OfferDescription, Explain, CancelExplain, Trace, CancelTrace, MarkMistake, NoteOutcome, Remember, LoadHistory, LoadRecent, PutText, LoadQueries, SaveQuery, DeleteQuery:
			}
		}
		for _, r := range Layout(state) {
			if in := r.Inside(); r.Pane == Query && (Size{Width: in.Width, Height: in.Height}) != told {
				t.Fatalf("after %#v: Neovim thinks it is %v, its pane holds %+v", event, told, in)
			}
		}
	}
}

func TestEditorIsNotStartedWithoutRoom(t *testing.T) {
	for _, size := range []Resized{{0, 0}, {80, 1}, {2, 24}, {80, 2}} {
		if state, effects := play(atQuery(), []Event{size}); len(effects) > 0 || state.Editor.Status != EditorIdle {
			t.Errorf("%+v: effects %#v, status %q", size, effects, state.Editor.Status)
		}
	}
}

// A slow config must not trap the user in the query pane.
func TestLeavingWhileNeovimStarts(t *testing.T) {
	state, effects := play(atQuery(), append([]Event{Resized{Width: 80, Height: 24}}, keys("ctrl+w h")...))
	if state.Focus != Sidebar || len(effects) != 1 {
		t.Errorf("focus %s, effects %#v", state.Focus, effects)
	}
}

func TestPaste(t *testing.T) {
	paste := Pasted{Text: "SELECT 1;\n<Esc>"}
	if _, effects := play(editing(t), []Event{paste}); !reflect.DeepEqual(effects, []Effect{PasteText(paste)}) {
		t.Errorf("in the query pane: %#v", effects)
	}
	if _, effects := play(editing(t), append(keys("ctrl+w h"), paste)); effects != nil {
		t.Errorf("in the sidebar: %#v, want nothing", effects)
	}
}

func TestEditorExit(t *testing.T) {
	t.Run("a normal quit ends the app", func(t *testing.T) {
		if _, effects := play(editing(t), []Event{EditorExited{}}); !reflect.DeepEqual(effects, []Effect{Exit{}}) {
			t.Errorf("effects = %#v", effects)
		}
	})

	crashed, effects := play(editing(t), []Event{EditorSplitsChanged{Directions: []string{"h"}}, EditorExited{Problem: "signal: killed"}})
	if effects != nil || crashed.Editor.Status != EditorStopped || crashed.Editor.Problem != "signal: killed" {
		t.Fatalf("after a crash: %#v, %+v", effects, crashed.Editor)
	}
	tests := []struct {
		name string
		keys string
		want []Effect
	}{
		{name: "keys go nowhere", keys: "d d"},
		{name: "ctrl+w still moves, whatever the old splits were", keys: "ctrl+w h ctrl+w l"},
		{name: "enter starts it again at the right size", keys: "enter", want: []Effect{StartEditor{Size: Size{Width: 53, Height: 22}}}},
		{name: "ctrl+q quits", keys: "ctrl+q", want: []Effect{Exit{}}},
		{name: "ctrl+q quits from the sidebar", keys: "ctrl+w h ctrl+q", want: []Effect{Exit{}}},
		{name: "colon in the sidebar has nowhere to go", keys: "ctrl+w h :"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, effects := play(crashed, keys(tt.keys)); !reflect.DeepEqual(effects, tt.want) {
				t.Errorf("effects = %#v, want %#v", effects, tt.want)
			}
		})
	}

	t.Run("restarting forgets the old screen", func(t *testing.T) {
		restarted, _ := play(crashed, keys("enter"))
		want := Editor{Status: EditorRunning, Size: Size{Width: 53, Height: 22}}
		if !reflect.DeepEqual(restarted.Editor, want) {
			t.Errorf("editor = %+v, want %+v", restarted.Editor, want)
		}
	})
	t.Run("a late frame does not revive it", func(t *testing.T) {
		if late, _ := play(crashed, []Event{mode("insert")}); !reflect.DeepEqual(late, crashed) {
			t.Errorf("state changed to %+v", late.Editor)
		}
	})
}

// In a field of a snippet the next key replaces it. Enter doesn't run anything
// there, so the status line must not say so.
func TestFieldsAreForTyping(t *testing.T) {
	state := editing(t)
	for mode, want := range map[string]keymap.Context{"visual_select": keymap.Typing, "visual": keymap.Query} {
		state.Editor.Screen.Mode = mode
		if got := KeyContext(state); got != want {
			t.Errorf("%s: %v, want %v", mode, got, want)
		}
	}
}
