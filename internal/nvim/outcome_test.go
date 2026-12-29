package nvim

import (
	"fmt"
	"strings"
	"testing"
)

func TestOutcomesShowBehindStatements(t *testing.T) {
	s := start(t, command)
	s.Input("ibegin;<CR>select é,<CR>  2; select 3;<CR>commit<Esc>")
	const text = "begin;\nselect é,\n  2; select 3;\n  commit"
	s.Input("ggVG<CR>")
	place := s.place("the request")
	note := func(statement, outcome string) {
		s.NoteOutcome(place[0], strings.Index(text, statement), statement, outcome)
	}
	shows := func(step string, want ...string) {
		t.Helper()
		s.waitFor(step, func() bool {
			lines := rows(s.screen)
			for i, line := range want {
				if strings.TrimRight(lines[i], " ") != line {
					return false
				}
			}
			return true
		})
	}
	note("begin", "✓ done")
	note("select é,\n  2", "✓ 1 row")
	note("select 3", "✓ 2 rows")
	note("commit", "✓ done")
	s.MarkMistake(place[0], strings.Index(text, "commit"), "commit", 0, 6, "a problem") // takes no outcome away
	shows("all of them", "begin;  ✓ done", "select é,", "  2; select 3;  ✓ 1 row  ✓ 2 rows")

	// They move along with their statement, and go when it changes.
	s.Input("ggO-- why<Esc>")
	shows("one line down", "-- why", "begin;  ✓ done")
	s.Input("4G0fex")
	shows("one changed", "-- why", "begin;  ✓ done", "select é,", "  2; slect 3;  ✓ 1 row")
	s.Input("3G0iexplain <Esc>")
	shows("something put before it", "-- why", "begin;  ✓ done", "explain select é,", "  2; slect 3;")

	// The next run takes the rest away, but a look at a plan doesn't.
	s.Input("2GgK")
	s.place("a plan")
	var left int
	s.lua("return #vim.api.nvim_buf_get_extmarks(0, vim.api.nvim_create_namespace('nvsql_outcomes'), 0, -1, {})", &left)
	if left == 0 {
		t.Error("a look at a plan took the outcomes away")
	}
	shows("a plan", "-- why", "begin;  ✓ done")
	s.Input("2G<CR>")
	s.place("the next run")
	shows("the next run", "-- why", "begin;")

	// What isn't there any more gets nothing.
	s.lua(fmt.Sprintf("require('nvsql').note(%d, 0, 'begin', 'late') return 1", place[0]), new(int))
	s.lua("require('nvsql').note(999, 0, 'begin', 'late') return 1", new(int))
	shows("too late", "-- why", "begin;")
}

// A key has to stay quick, however many outcomes there are.
func TestManyOutcomesAreCheap(t *testing.T) {
	s := start(t, command)
	var noting, typing float64
	s.lua(`local lines = {}
		for i = 1, 1000 do lines[i] = 'insert into a_table values (1);' end
		vim.api.nvim_buf_set_lines(0, 0, -1, true, lines)
		local begin = vim.uv.hrtime()
		for i = 1, 1000 do require('nvsql').note(vim.api.nvim_get_current_buf(), (i - 1) * 32, lines[i]:sub(1, -2), 'done') end
		vim.g.noting = (vim.uv.hrtime() - begin) / 1e6
		begin = vim.uv.hrtime()
		for i = 1, 10 do vim.api.nvim_exec_autocmds('TextChangedI', {}) end
		vim.g.typing = (vim.uv.hrtime() - begin) / 1e7
		return vim.g.noting`, &noting)
	s.lua("return vim.g.typing", &typing)
	t.Logf("%.0f ms for all, %.1f ms per key", noting, typing)
	if noting > 5000 || typing > 50 { // far from what it takes, for busy machines
		t.Errorf("%.0f ms for all, %.1f ms per key", noting, typing)
	}
}
