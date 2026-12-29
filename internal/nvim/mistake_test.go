package nvim

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

// mistakes lists what is marked: line, first and last column, and message.
func (s *session) mistakes() []string {
	s.t.Helper()
	var found []string
	s.lua(`return vim.tbl_map(function(d)
		return ('%d:%d-%d:%d %s'):format(d.lnum, d.col, d.end_lnum, d.end_col, d.message)
	end, vim.diagnostic.get(nil))`, &found)
	return found
}

func (s *session) marked(step string, want ...string) {
	s.t.Helper()
	var got []string
	for range 100 {
		if got = s.mistakes(); len(got) == len(want) && (len(got) == 0 || reflect.DeepEqual(got, want)) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.t.Errorf("%s: got %q, want %q", step, got, want)
}

func (s *session) place(step string) [2]int {
	s.t.Helper()
	s.asked(step)
	return <-s.places
}

func TestMistakesAreMarked(t *testing.T) {
	s := start(t, command)
	s.Input("iselect 1;<CR>select é,<CR>  nme;<CR>select 3;<Esc>")
	const text, statement = "select 1;\nselect é,\n  nme;\n  select 3;", "select é,\n  nme"
	at := strings.Index(text, statement)
	name := strings.Index(statement, "nme")
	s.Input("2G0<CR>")
	place := s.place("the request")
	if place[0] == 0 || place[1] != 0 {
		t.Fatalf("place %v", place)
	}
	mark := func() { s.MarkMistake(place[0], at, statement, name, name+3, "Unknown column") }

	mark()
	s.marked("a name", "2:2-2:5 Unknown column")
	s.sees("nme;   Unknown column")
	var underlined bool
	s.lua(`return #vim.tbl_filter(function(m) return m[4].hl_group == 'DiagnosticUnderlineError' end,
		vim.api.nvim_buf_get_extmarks(0, -1, 0, -1, { details = true })) == 1`, &underlined)
	if !underlined {
		t.Error("not underlined")
	}

	// Work elsewhere leaves it alone, also when that moves the line.
	s.Input("Goselect 4;<Esc>")
	s.waitFor("the new line", func() bool { return strings.Contains(strings.Join(rows(s.screen), "\n"), "select 4;") })
	s.marked("more text below", "2:2-2:5 Unknown column")
	s.Input("ggOselect 0;<Esc>")
	s.waitFor("the mark one line further down", func() bool {
		lines := rows(s.screen)
		return strings.HasPrefix(lines[0], "select 0;") && strings.Contains(lines[3], "nme;   Unknown column")
	})
	// Repairing it takes it away, already while typing.
	s.Input("4G$ia")
	s.marked("repaired")
	s.Input("<Esc>uu")
	s.waitForUnlocked("the text from before", func() bool { return strings.HasPrefix(s.buffer(), text) }, &[]string{})

	mark()
	s.marked("again", "2:2-2:5 Unknown column")
	s.Input("1G<CR>")
	s.place("the next request")
	s.marked("the next request")

	// Without a place, there is a message but nothing underlined.
	s.MarkMistake(place[0], at, statement, 0, 0, "Duplicate entry")
	s.marked("only a line", "1:0-1:0 Duplicate entry")
	s.sees("select é,   Duplicate entry")
	s.lua(`return #vim.tbl_filter(function(m) return m[4].hl_group == 'DiagnosticUnderlineError' end,
		vim.api.nvim_buf_get_extmarks(0, -1, 0, -1, { details = true })) == 0`, &underlined)
	if !underlined {
		t.Error("something is underlined")
	}
}

// By the time a slow answer comes, anything may have happened.
func TestLateMistakes(t *testing.T) {
	s := start(t, command)
	s.Input("iselect 1;<CR>select nme;<Esc><CR>")
	place := s.place("the request")
	mark := func() { // and wait for it
		s.lua(fmt.Sprintf("require('nvsql').mark(%d, 10, 'select nme', 7, 10, 'Unknown column') return 1", place[0]), new(int))
	}
	mark()
	s.marked("in time", "1:7-1:10 Unknown column")
	none := func(step string) {
		t.Helper()
		if got := s.mistakes(); len(got) > 0 {
			t.Errorf("%s: %q", step, got)
		}
	}
	for _, step := range []struct{ name, keys, text string }{
		{"changed", "2G$ia<Esc>", "select 1;\nselect nmea;"},
		{"moved", "uggOx<Esc>", "x\nselect 1;\nselect nme;"},
		{"shorter", "dG", ""},
	} {
		s.Input(step.keys)
		s.waitForUnlocked(step.name, func() bool { return s.buffer() == step.text }, &[]string{})
		mark()
		none(step.name)
	}
	s.Input(":enew!<CR>:bwipeout! #<CR>")
	mark()
	none("the buffer is gone")
}

func TestPlaceOfASelection(t *testing.T) {
	s := start(t, command)
	s.Input("iaé one<CR>two three<CR>four<Esc>")
	const text = "aé one\ntwo three\nfour"
	for _, step := range []struct {
		name, keys, want string
		nowhere          bool
	}{
		{"letters", "gg0wvjw<CR>", "one\ntwo t", false},
		{"backwards", "2G0wvb<CR>", "two t", false},
		{"lines", "2G$Vj<CR>", "two three\nfour", false},
		{"a block", "gg0<C-v>jl<CR>", "", true},
	} {
		s.Input(step.keys)
		got, place := s.asked(step.name), <-s.places
		if step.nowhere {
			if place[0] != 0 {
				t.Errorf("%s: %v", step.name, place)
			}
			continue
		}
		if place[0] == 0 || got != fmt.Sprintf("0 true %s", step.want) || !strings.HasPrefix(text[min(place[1], len(text)):], step.want) {
			t.Errorf("%s: %q at %v", step.name, got, place)
		}
	}
}

// Neovim must draw it at once, not with the next key.
func TestMistakesShowAtOnce(t *testing.T) {
	for name, s := range map[string]*session{"plain": start(t, command), "built-in config": startWith(t, builtIn, nil)} {
		s.Input("iselect nme;<CR><CR>select 5 5;<Esc>")
		shows := func(step string, want, gone string) {
			t.Helper()
			s.waitFor(name+": "+step, func() bool {
				screen := strings.Join(rows(s.screen), "\n")
				return (want == "" || strings.Contains(screen, want)) && !strings.Contains(screen, gone)
			})
		}
		press := func(move, key string) { // like the app, one key at a time
			for _, k := range append(strings.Split(move, ""), regexp.MustCompile(`<\w+>|\w`).FindAllString(key, -1)...) {
				s.Input(k)
				time.Sleep(10 * time.Millisecond)
			}
		}
		for _, key := range []string{"<CR>", "gK", "g<CR>"} {
			press("3G", key)
			place := s.place(key)
			s.MarkMistake(place[0], 13, "select 5 5", 9, 10, "syntax error")
			shows("first "+key, "syntax error", "Unknown")
			press("1G", key)
			s.place(key)
			s.MarkMistake(place[0], 0, "select nme", 7, 10, "Unknown column")
			shows("second "+key, "Unknown column", "syntax error")
			press("3G", key)
			s.place(key)
			shows("no mistake "+key, "", "Unknown")
		}
	}
}

// ctrl+j and ctrl+k go to a mistake, from either side. Without one they are Vim's
// own keys.
func TestKeysForMistakes(t *testing.T) {
	s := startWith(t, builtIn, nil)
	s.Input("iselect 1;<CR><CR>select nme;<CR><CR>select 2;<Esc>")
	cursor := func(step, keys, want string) {
		t.Helper()
		s.Input(keys)
		var got string
		for range 100 {
			s.lua("return table.concat(vim.api.nvim_win_get_cursor(0), ':')", &got)
			if got == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Errorf("%s: at %s, want %s", step, got, want)
	}
	cursor("down", "gg0<C-j>", "2:0")
	cursor("nothing", "3G0<C-k>", "3:0")
	s.Input("3G<CR>")
	s.MarkMistake(s.place("the request")[0], 11, "select nme", 7, 10, "Unknown column")
	s.marked("the mistake", "2:7-2:10 Unknown column")
	cursor("next", "gg0<C-j>", "3:7")
	cursor("previous", "G0<C-k>", "3:7")
	cursor("next, around the end", "G0<C-j>", "3:7")
	cursor("previous, around the start", "gg0<C-k>", "3:7")
	s.Input("x")
	s.marked("repaired")
	cursor("down again", "gg0<C-j>", "2:0")
}
