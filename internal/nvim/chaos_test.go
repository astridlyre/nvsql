package nvim

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"testing"
)

// Users close, split and shuffle things in ways nobody thought of. Whatever
// they did, closing everything must bring them back to their queries, which
// must still be saved, and definitions must still open.
func TestNothingBreaksTheQueries(t *testing.T) {
	moves := []string{
		"bd", "bw", "bun", "%bd", "tabonly", "only", "new", "vsplit", "tabnew", "enew", "e other.sql", "e third.sql",
		"close", "tabclose", "tabnext", "bnext", "b 1", "bprevious", "tab split", "wincmd T", "wincmd w", "hide", "stopinsert",
		"normal! ihello", "normal! dd", "undo", "file renamed", "set nohidden", "set hidden", "terminal", "copen", "help", "cclose", "helpclose",
		"SHOW", "QUERIES", "q-key",
	}
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			random := rand.New(rand.NewPCG(seed, 7))
			s := start(t, command)
			dir := t.TempDir()
			path := filepath.Join(dir, "work.sql")
			s.OpenQueries(path, "mysql")
			var done []string
			t.Cleanup(func() {
				if t.Failed() {
					t.Logf("after %s", strings.Join(done, ", "))
				}
			})
			for range 40 {
				move := moves[random.IntN(len(moves))]
				done = append(done, move)
				switch move {
				case "SHOW":
					s.ShowDefinition("people", people)
				case "QUERIES":
					s.OpenQueries(path, "mysql")
				case "q-key":
					var reading bool
					if s.lua("return vim.bo.buftype == 'nofile' and vim.bo.filetype == 'sql'", &reading); reading {
						s.Input("q")
					}
				default:
					var ignored any
					s.lua("pcall(vim.cmd, 'silent! "+strings.ReplaceAll(move, "'", "''")+"')", &ignored)
				}
				// What we report has to match what is there.
				s.waitForUnlocked("a right report after "+strings.Join(done, ", "), func() bool {
					var reading bool
					s.lua("return vim.bo.buftype == 'nofile' and vim.bo.filetype == 'sql'", &reading)
					s.mu.Lock()
					defer s.mu.Unlock()
					return s.reading == reading
				}, &[]string{})
			}

			var ignored any
			s.lua(`vim.cmd('silent! tabonly! | silent! only! | silent! %bwipeout!')`, &ignored)
			s.waitForUnlocked("the queries after "+strings.Join(done, ", "), func() bool { return s.name() == path }, &[]string{})
			s.Input("<Esc>Gostill here<Esc>")
			s.waitForUnlocked("the text to be saved after "+strings.Join(done, ", "), func() bool { return strings.Contains(read(path), "still here") }, &[]string{})
			s.ShowDefinition("people", people)
			s.isReading(true)
			s.Input("q")
			s.isReading(false)
			if s.name() != path {
				t.Errorf("landed in %q", s.name())
			}
		})
	}
}
