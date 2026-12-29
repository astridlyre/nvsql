package app

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
)

func TestSearchInTheSidebar(t *testing.T) {
	schema := db.Schema{Current: "shop", Others: "Other databases",
		Tables: []db.Table{
			{Namespace: "shop", Name: "customers", Columns: []db.Column{{Name: "id"}, {Name: "order_note"}}},
			{Namespace: "shop", Name: "items"},
			{Namespace: "shop", Name: "Orders"},
			{Namespace: "archive", Name: "orders_old"},
		},
		Objects: []db.Object{{Namespace: "shop", Kind: db.Procedure, Name: "clean_orders"}},
	}
	start, _ := play(connected(), append([]Event{SchemaLoaded{Connection: 1, Schema: schema}}, keys("ctrl+w h g g")...))
	for _, tt := range []struct{ name, typed, want string }{
		{"while typing", "/ o r d", "Orders"},
		{"each letter counts from the start", "/ i d backspace t", "items"},
		{"accepted", "/ o r d enter", "Orders"},
		{"next, in a closed group", "/ o r d enter n", "clean_orders"},
		{"next, in another database", "/ o r d enter n n", "orders_old"},
		{"around the end", "/ o r d enter n n n", "Orders"},
		{"around the start", "/ o r d enter N", "orders_old"},
		{"a capital", "/ O r enter n", "Orders"},
		{"columns of an open table", "j l / o r d", "customers.order_note"},
		{"but not of a closed one", "/ n o t e", ""},
		{"another database itself", "/ a r c h", "archive"},
		{"not a heading", "/ t a b l e s", ""},
		{"given up", "j j / o r d esc", "items"},
		{"given up with ctrl+c", "j j / o r d ctrl+c", "items"},
		{"the last pattern again", "/ o r d enter / enter", "clean_orders"},
		{"erased to nothing", "j j / o backspace", "items"},
		{"and once more", "j j / o backspace backspace j", "Orders"},
		{"a whole word", "j j / o r d ctrl+w", "items"},
		{"n without a pattern", "j j n", "items"},
		{"up", "G ? o r d", "clean_orders"},
		{"up, around the start", "g g ? o r d enter", "orders_old"},
		{"up, each letter counts from the start", "j j j ? i backspace c u s", "customers"},
		{"up, given up", "j j ? o r d esc", "items"},
	} {
		state, _ := play(start, keys(tt.typed))
		got := strings.Trim(state.Selected.Name+"."+state.Selected.Column, ".")
		if got == "" && state.Selected.Group == "" {
			got = state.Selected.Namespace
		}
		if got != tt.want {
			t.Errorf("%s: at %+v, want %q", tt.name, state.Selected, tt.want)
		}
	}

	// Giving up also closes what the search opened.
	before := outline(start)
	if state, _ := play(start, keys("/ c l e a n")); outline(state) == before {
		t.Error("nothing opened")
	}
	if state, _ := play(start, keys("/ c l e a n esc")); outline(state) != before || state.Search.Open {
		t.Errorf("after esc:\n%s", outline(state))
	}
	state, _ := play(start, keys("/ x y z"))
	if !state.Search.Missing || KeyContext(state) != keymap.Searching {
		t.Errorf("missing: %+v", state.Search)
	}
	if state, _ = play(state, keys("enter")); !strings.Contains(state.Notice, "xyz") || state.Search.Open {
		t.Errorf("notice %q", state.Notice)
	}
	if state, _ = play(state, keys("n")); !strings.Contains(state.Notice, "xyz") {
		t.Errorf("n: notice %q", state.Notice)
	}
}

func TestSearchInResults(t *testing.T) {
	result := letters()
	result.Rows[1][2] = text(strings.Repeat("x", 100) + "One more")
	start := inResults(result)
	for typed, want := range map[string][2]int{ // row, column
		"/ t w o":                 {0, 1},
		"/ o n e enter":           {0, 1},
		"/ o n e enter n":         {1, 2}, // though it is cut off on the screen
		"/ o n e enter n n":       {0, 1},
		"/ o n e enter N":         {1, 2},
		"/ O n e enter":           {1, 2},
		"/ n u l l":               {0, 2}, // as it shows
		"j l / o n e":             {1, 2}, // from the cursor on
		"j l / o n e esc":         {1, 1},
		"j l / z z z enter":       {1, 1},
		"/ o n e enter n enter n": {1, 2}, // stays in the row

		"j ? o n e":       {0, 1},
		"? o n e":         {1, 2}, // around the start
		"? o n e enter n": {0, 1},
		"? T w o enter":   {0, 0}, // not found, so nothing moves
	} {
		state, _ := play(start, keys(typed))
		if got := [2]int{state.Run.Row, state.Run.Column}; got != want {
			t.Errorf("%q: %v, want %v", typed, got, want)
		}
	}

	// A pattern goes along to another pane.
	state, _ := play(start, append([]Event{SchemaLoaded{Connection: 1, Schema: store}}, keys("/ c u s t enter ctrl+w h g g n")...))
	if state.Selected.Name != "customers" {
		t.Errorf("in the sidebar: %+v", state.Selected)
	}
	if state, _ := play(connected(), keys("ctrl+w j /")); state.Search.Open || state.Notice == "" {
		t.Error("there is nothing to search")
	}
}

func TestSearchInAWholeRow(t *testing.T) {
	result := letters()
	result.Rows[0][1] = text("first line\nsecond line\n" + strings.Repeat("a", 60) + "needle" + strings.Repeat("b", 60))
	for width := 70; width < 130; width++ { // wherever the line breaks
		state, _ := play(inResults(result), append([]Event{Resized{Width: width, Height: 40}}, keys("enter / n e e d l e enter")...))
		r := state.Record
		rest := r.Lines[r.Line].Text + r.Lines[min(r.Line+1, len(r.Lines)-1)].Text
		if at := strings.Index(rest, "needle"); state.Run.Column != 1 || at < 0 || at >= len(r.Lines[r.Line].Text) {
			t.Fatalf("width %d: at %d %q", width, r.Line, rest)
		}
	}
	if state, _ := play(inResults(result), keys("enter / l i n e s e c o n d enter")); state.Notice == "" {
		t.Error("two lines of the value are not one word")
	}
	start, _ := play(inResults(result), keys("enter"))
	for typed, line := range map[string]int{"/ l i n e enter": 1, "/ l i n e enter n": 2, "/ n o t e": len(start.Record.Lines) - 1, "G ? l i n e": 2, "G ? l i n e enter n": 1, "j / l i n e esc": 1} {
		if state, _ := play(start, keys(typed)); state.Record.Line != line {
			t.Errorf("%q: line %d, want %d", typed, state.Record.Line, line)
		}
	}
}

func TestMarked(t *testing.T) {
	start := inResults(letters())
	for typed, want := range map[string]string{
		"/ o n": "on", "/ o n enter": "on", "/ o n enter n": "on", "/ o n enter j": "", "/ o n esc": "", "/ o n enter j n": "on", "/ z enter": "",
	} {
		state, _ := play(start, keys(typed))
		if got := Marked(state, Results); got != want || Marked(state, Sidebar) != "" {
			t.Errorf("%q: %q, want %q", typed, got, want)
		}
	}
}

// Another search may go the other way, but only once it is accepted. Neovim does
// the same with these keys.
func TestSearchDirection(t *testing.T) {
	result := db.Result{Columns: []string{"a"}}
	for _, value := range []string{"x1", "a", "x3", "b", "x5", "c", "x7"} {
		result.Rows = append(result.Rows, []db.Value{text(value)})
	}
	start, _ := play(inResults(result), keys("j j j"))
	for typed, want := range map[string]int{ // counted from 1, from line 4
		"? x enter": 3, "? x enter n": 1, "? x enter N": 5, "? x enter n n": 7,
		"/ x enter ? enter": 3, "/ x enter ? enter n": 1, "? x enter / enter": 5, "? x enter / enter n": 7,
		"/ x enter ? a esc n": 7, "? x enter / a esc n": 1, "? x enter / a ctrl+c n": 1, "? x enter / backspace n": 1,
		"? z z enter": 4, "? enter": 4, "? x enter ctrl+w h ctrl+w l ctrl+w j n": 1,
	} {
		state, _ := play(start, append([]Event{SchemaLoaded{Connection: 1, Schema: store}}, keys(typed)...))
		if state.Run.Row+1 != want {
			t.Errorf("%q: line %d, want %d", typed, state.Run.Row+1, want)
		}
	}
	// Both ways visit the same matches.
	result.Rows = slices.Repeat(result.Rows, 5)
	start, _ = play(inResults(result), keys("/ x enter"))
	down, up := []int{}, []int{}
	for range 20 {
		down, start = append(down, start.Run.Row), pressedKey(start, "n")
	}
	start, _ = play(start, keys("? enter"))
	for range 20 {
		up, start = append(up, start.Run.Row), pressedKey(start, "n")
	}
	slices.Sort(down)
	slices.Sort(up)
	if !slices.Equal(down, up) || slices.Contains(down, 1) {
		t.Errorf("down %v\nup   %v", down, up)
	}
}

func pressedKey(state State, key string) State {
	state, _ = play(state, keys(key))
	return state
}

// Every key goes into the prompt, also those that mean something elsewhere.
func TestSearchPromptGetsEveryKey(t *testing.T) {
	state, effects := play(inResults(letters()), keys("/ y c e j q / ? n N space ctrl+q"))
	if state.Search.Input.Text != "ycejq/?nN " || len(marksOf(effects)) > 0 {
		t.Errorf("%q, %v", state.Search.Input.Text, effects)
	}
	state, _ = play(state, []Event{Pasted{Text: "pasted\n"}})
	if state.Search.Input.Text != "ycejq/?nN pasted" {
		t.Errorf("%q", state.Search.Input.Text)
	}
	// Nothing may take the focus from under it.
	browser, _ := play(browsing(), keys("j s /"))
	after, effects := play(browser, []Event{Inspected{ID: browser.Asked.ID, Text: "create table"}})
	if !after.Search.Open || after.Focus != Sidebar || len(marksOf(effects)) > 0 {
		t.Errorf("open %v, focus %s, %v", after.Search.Open, after.Focus, effects)
	}
}

// marksOf leaves out what has nothing to do with keys.
func marksOf(effects []Effect) []string {
	var names []string
	for _, effect := range effects {
		if name := reflect.TypeOf(effect).Name(); strings.Contains("Copy Export Exit SendKeys ShowDefinition RunQuery", name) {
			names = append(names, fmt.Sprintf("%+v", effect))
		}
	}
	return names
}

// Searching a result as large as they get must not hold up the typing.
func BenchmarkSearchResults(b *testing.B) {
	result := db.Result{Columns: []string{"a", "b"}}
	for range 1000 {
		result.Rows = append(result.Rows, []db.Value{text(strings.Repeat("some text and more, ", 1600)), text(strings.Repeat("some text and more, ", 1600))})
	}
	state := inResults(result)
	state, _ = play(state, keys("/"))
	for b.Loop() {
		_, _ = play(state, keys("q"))
	}
}
