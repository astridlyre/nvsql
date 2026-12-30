package nvim

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Each line of SQL has one below that says which colour its letters have: S for a word of
// the language, T for a type, F for a function, C for a comment, P for a value with a name or
// a tag, I for a name in quotes, " for a text and # for a number.
const colours = `
select "Order", 'it''s' from t where a = 1.5e3 and b is null
SSSSSS IIIIIII  """"""" SSSS   SSSSS     ##### SSS   SS PPPP
select data #>> '{a,b}', x::int, y::mood -- it's
SSSSSS          """""""     TTT     TTTT CCCCCCC
select e'\'' || 'x', count(*) /* a /* b */ c */ from t
SSSSSS """""    """  FFFFF    CCCCCCCCCCCCCCCCC SSSS
remaining text, name text, a$b$c int
          TTTT       TTTT        TTT
do $body$ begin my_own('it'); end $body$; select 1
SS PPPPPP SSSSS FFFFFF """"   SSS PPPPPP  SSSSSS #
select $$it's$$, 1 returning x
SSSSSS PP  ""PP  # SSSSSSSSS
select e'a' 'b\', type, value from t
SSSSSS """" """"              SSSS
`

func (s *session) shades(line int, text string) string {
	s.t.Helper()
	var found string
	s.lua(fmt.Sprintf(`
		local names = { Statement = 'S', Type = 'T', Function = 'F', Comment = 'C', String = '"', Number = '#', Constant = '#', sqlBody = ' ', Identifier = 'I', Special = 'P' }
		local found = {}
		for column = 1, %d do
			local name = vim.fn.synIDattr(vim.fn.synIDtrans(vim.fn.synID(%d, column, 1)), 'name')
			found[column] = names[name] or (name == '' and ' ' or '?')
		end
		return (table.concat(found):gsub(' +$', ''))`, len(text), line), &found)
	return found
}

func (s *session) fill(text string) {
	s.t.Helper()
	s.lua(fmt.Sprintf("vim.api.nvim_buf_set_lines(0, 0, -1, true, vim.split(%q, '\\n')); return ''", text), new(string))
}

func TestPostgresColours(t *testing.T) {
	asConfig := append(slices.Clone(command), "--cmd", "lua require('nvsql.config')") // before Vim turns on its colours
	lines := strings.Split(strings.Trim(colours, "\n"), "\n")
	for name, command := range map[string][]string{"the built-in config": builtIn, "a config of one's own": asConfig} {
		s := start(t, command)
		folder := t.TempDir()
		open := func(adapter string) {
			s.OpenQueries(filepath.Join(folder, adapter+".sql"), adapter)
			s.waitFor("the queries", func() bool {
				var file string
				s.lua("return vim.fn.expand('%:t')", &file)
				return file == adapter+".sql"
			})
		}
		open("mysql")
		s.fill("select # x")
		if got := s.shades(1, "select # x"); got != "SSSSSS CCC" {
			t.Errorf("%s: MySQL has %q", name, got)
		}
		open("postgres")
		var sql []string
		for i := 0; i < len(lines); i += 2 {
			sql = append(sql, lines[i])
		}
		s.fill(strings.Join(sql, "\n"))
		for i, text := range sql {
			if got, want := s.shades(i+1, text), lines[2*i+1]; got != want {
				t.Errorf("%s:\n%s\n%s\n%s, not this", name, text, want, got)
			}
		}
		s.ShowDefinition("f", "create function f() returns int as $$ select 1 $$")
		s.waitFor("the definition", func() bool { return s.tabs() == 2 })
		if got := s.shades(1, "create function f()"); got != "SSSSSS SSSSSSSS F" {
			t.Errorf("%s: a definition has %q", name, got)
		}
		open("mysql")
		if got := s.shades(1, "select # x"); got != "SSSSSS CCC" {
			t.Errorf("%s: back in MySQL: %q", name, got)
		}
	}
}
