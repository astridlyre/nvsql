package app

import (
	"fmt"
	"reflect"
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
	for typed, line := range map[string]int{"/ l i n e enter": 1, "/ l i n e enter n": 2, "/ n o t e": len(start.Record.Lines) - 1, "j / l i n e esc": 1} {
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

// Every key goes into the prompt, also those that mean something elsewhere.
func TestSearchPromptGetsEveryKey(t *testing.T) {
	state, effects := play(inResults(letters()), keys("/ y c e j q / n N space ctrl+q"))
	if state.Search.Input.Text != "ycejq/nN " || len(marksOf(effects)) > 0 {
		t.Errorf("%q, %v", state.Search.Input.Text, effects)
	}
	state, _ = play(state, []Event{Pasted{Text: "pasted\n"}})
	if state.Search.Input.Text != "ycejq/nN pasted" {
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
