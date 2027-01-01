package nvim

import (
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/screen"
)

// Without -n, each run would leave swap files behind in the developer's own
// Neovim, until there are too many.
var command = []string{"nvim", "--embed", "--clean", "-n"}

// session runs a real Neovim and keeps the screen its events add up to.
type session struct {
	*Editor
	t      *testing.T
	exited chan error
	runs   chan string
	places chan [2]int // of the texts in runs
	asks   chan [2]any // id, and the text with the cursor as |
	hovers chan [2]any // the same for K

	mu     sync.Mutex
	screen screen.Screen
	splits string

	palette bool
	reading bool
	closed  int
	silent  bool
	queries string // that came with the last request
}

func start(t *testing.T, command []string) *session {
	t.Helper()
	return startSession(t, command, Setup{Width: 60, Height: 12}, slog.New(slog.DiscardHandler))
}

func startSession(t *testing.T, command []string, setup Setup, logger *slog.Logger) *session {
	t.Helper()
	s := &session{t: t, exited: make(chan error, 1), runs: make(chan string, 10), places: make(chan [2]int, 10), asks: make(chan [2]any, 100), hovers: make(chan [2]any, 10)}
	if setup.Keys == nil {
		setup.Keys = keymap.ForNeovim(keymap.Default)
	}
	t.TempDir() // what comes first is cleaned up last: no folder of the test may go while Neovim writes to it
	editor, err := Start(command, setup, Handlers{
		Redraw: func(events [][]any) {
			changes, err := screen.Decode(events)
			if err != nil {
				t.Errorf("decode: %v", err)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			s.screen = s.screen.Apply(changes)
		},
		Splits: func(directions []string) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.splits = strings.Join(directions, "")
		},
		Run: func(r Request) {
			s.places <- [2]int{r.Buffer, r.At}
			s.mu.Lock()
			s.queries = r.Queries
			s.mu.Unlock()
			s.runs <- strings.TrimPrefix(r.Purpose+" ", "run ") + fmt.Sprint(r.Cursor, r.Selected, " ", r.Text)
		},
		Hover:    func(id int, text string, cursor int) { s.hovers <- [2]any{id, text[:cursor] + "|" + text[cursor:]} },
		Complete: func(id int, text string, cursor int) { s.asks <- [2]any{id, text[:cursor] + "|" + text[cursor:]} },
		Exit:     func(err error) { s.exited <- err },
		Reading: func(reading bool) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.reading = reading
		},
		Silent: func(silent bool) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.silent = silent
		},
		Show: func(list string) { s.runs <- list },
		Save: func(name string, r Request) {
			s.mu.Lock()
			s.queries = r.Queries
			s.mu.Unlock()
			s.runs <- fmt.Sprintf("save %q %d %v %s", name, r.Cursor, r.Selected, r.Text)
		},
		Closed: func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.closed++
		},
		Colors: func(palette bool) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.palette = palette
		},
	}, logger)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = editor.Close() })
	s.Editor = editor
	s.waitFor("the first frame", func() bool { return s.screen.Mode == "normal" })
	return s
}

// waitFor polls until done, holding the lock while it looks.
func (s *session) waitFor(what string, done func() bool) {
	s.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		s.mu.Lock()
		ok := done()
		s.mu.Unlock()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.t.Fatalf("never saw %s; mode %q, splits %q, screen:\n%s", what, s.screen.Mode, s.splits, strings.Join(rows(s.screen), "\n"))
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func rows(s screen.Screen) []string {
	lines := make([]string, len(s.Rows))
	for y, row := range s.Rows {
		for _, cell := range row {
			lines[y] += cell.Text
		}
	}
	return lines
}

func (s *session) lua(code string, result any) {
	s.t.Helper()
	call := s.rpc.Go("nvim_exec_lua", nil, result, code, []any{})
	select {
	case <-call.Done:
		if call.Err != nil {
			s.t.Fatalf("lua: %v", call.Err)
		}
	case <-time.After(3 * time.Second): // it sits at a prompt
		s.mu.Lock()
		defer s.mu.Unlock()
		s.t.Fatalf("no answer to %s; mode %q, screen:\n%s", code, s.screen.Mode, strings.Join(rows(s.screen), "\n"))
	}
}

// The strongest check we have: after all kinds of edits, every cell of our
// grid must equal what Neovim itself says is on its screen.
func TestScreenMatchesNeovim(t *testing.T) {
	s := start(t, command)
	steps := []struct{ name, keys string }{
		{"typing", "iSELECT id, naïve FROM users;<CR>-- 日本語 e\u0301 👍<Esc>"},
		{"long text that wraps", "o" + strings.Repeat("word ", 30) + "<Esc>"},
		{"many lines, scrolled", ":for i in range(200) | call append('$', 'line ' .. i) | endfor<CR>G"},
		{"scroll by lines", "20<C-y>7<C-e>"},
		{"scroll by pages", "gg<C-f><C-f><C-b>"},
		{"horizontal split", "<C-w>s<C-w>jG<C-u>"},
		{"vertical split, scrolled", "<C-w>v<C-w>l5<C-y>"},
		{"syntax and line numbers", ":set ft=sql number cursorline<CR>gg"},
		{"search highlights", "/id<CR>"},
		{"delete and undo", "ggddddu"},
		{"close the splits", "<C-w>o"},
	}
	for _, step := range steps {
		s.Input(step.keys)
		s.sameAsNeovim(step.name)
	}
	for _, size := range [][2]int{{30, 6}, {100, 30}, {60, 12}} {
		s.Resize(size[0], size[1])
		s.waitFor("the new size", func() bool { return s.screen.Width == size[0] && s.screen.Height == size[1] })
		s.sameAsNeovim("resize")
	}
}

func (s *session) sameAsNeovim(step string) {
	s.t.Helper()
	var truth []string
	s.waitForUnlocked("the same screen as Neovim after "+step, func() bool {
		s.lua(`
			vim.cmd.redraw()
			local rows = {}
			for y = 1, vim.o.lines do
				local row = {}
				for x = 1, vim.o.columns do row[x] = vim.fn.screenstring(y, x) end
				rows[y] = table.concat(row)
			end
			return rows`, &truth)
		s.mu.Lock()
		defer s.mu.Unlock()
		return strings.Join(rows(s.screen), "\n") == strings.Join(truth, "\n")
	}, &truth)
}

func (s *session) waitForUnlocked(what string, done func() bool, truth *[]string) {
	s.t.Helper()
	for deadline := time.Now().Add(3 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.t.Fatalf("never saw %s\nours:\n%s\nNeovim's:\n%s", what, strings.Join(rows(s.screen), "\n"), strings.Join(*truth, "\n"))
		}
	}
}

func TestInputKeepsItsOrder(t *testing.T) {
	s := start(t, command)
	want := strings.Repeat("the quick brown fox ", 20)
	s.Input("i")
	for _, r := range want {
		s.Input(string(r))
	}
	s.Paste("pasted <Esc>\nsecond line")
	s.Input("typed after")
	var got string
	s.waitForUnlocked("the whole text", func() bool {
		s.lua(`return table.concat(vim.api.nvim_buf_get_lines(0, 0, -1, true), "\n")`, &got)
		return got == want+"pasted <Esc>\nsecond linetyped after"
	}, &[]string{})
}

func TestSplitsAreReported(t *testing.T) {
	s := start(t, command)
	for _, step := range []struct{ keys, want string }{
		{"<C-w>s", "j"}, {"<C-w>j", "k"}, {"<C-w>v", "kl"}, {"<C-w>l", "hk"},
		{":tabnew<CR>", ""}, {"gt", "hk"}, {"<C-w>c", "k"}, {"<C-w>o", ""},
		// Closing or moving a split we are not in fires no WinEnter.
		{"<C-w>s", "j"}, {":2close<CR>", ""}, {"<C-w>v", "l"}, {"<C-w>L", "h"},
		{"<C-w>K", "j"}, {"<C-w>x", "j"}, {"<C-w>r", "k"},
	} {
		s.Input(step.keys)
		s.waitFor("splits "+step.want+" after "+step.keys, func() bool { return s.splits == step.want })
	}
}

// Neovim stops answering ordinary requests while it waits at a prompt. Keys
// must still get through, or the user could never answer it.
func TestPromptsDoNotLockUp(t *testing.T) {
	s := start(t, command)
	s.Input(`:echo "one\ntwo\nthree"<CR>`)
	s.waitFor("the prompt", func() bool { return strings.Contains(strings.Join(rows(s.screen), "\n"), "Press ENTER") })
	s.Resize(50, 10)
	s.Input("<CR>")
	s.Input("ihello")
	s.waitFor("typed text", func() bool { return strings.Contains(strings.Join(rows(s.screen), "\n"), "hello") })
}

func TestExitIsReported(t *testing.T) {
	tests := []struct {
		name    string
		end     func(*session)
		wantErr string
	}{
		{name: "quit", end: func(s *session) { s.Input(":qa<CR>") }},
		{name: "failure", end: func(s *session) { s.Input(":cq 3<CR>") }, wantErr: "exit status 3"},
		{name: "killed", end: func(s *session) { _ = s.process.Process.Kill() }, wantErr: "killed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := start(t, command)
			tt.end(s)
			select {
			case err := <-s.exited:
				if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
					t.Errorf("exit error = %v, want %q", err, tt.wantErr)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("the exit was not reported")
			}
			s.Input("x") // harmless once it is gone
			s.Resize(10, 10)
		})
	}
}

func TestStartFailures(t *testing.T) {
	if _, err := Start([]string{"no-such-editor"}, Setup{Width: 60, Height: 12}, Handlers{}, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "no-such-editor") {
		t.Errorf("missing program: error = %v", err)
	}

	exited := make(chan error, 1)
	editor, err := Start([]string{"sh", "-c", "echo it broke >&2; exit 1"}, Setup{Width: 60, Height: 12},
		Handlers{Exit: func(err error) { exited <- err }}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = editor.Close() }()
	select {
	case err := <-exited:
		if err == nil || !strings.Contains(err.Error(), "it broke") {
			t.Errorf("error = %v, want what the program printed", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the exit was not reported")
	}
}

// Neovim leaves by itself even from an endless loop, so this uses a program
// that ignores its input to check the use of force. It neither saves nor leaves.
func TestCloseKillsWhatDoesNotLeave(t *testing.T) {
	exited := make(chan error, 1)
	editor, err := Start([]string{"sleep", "30"}, Setup{Width: 60, Height: 12}, Handlers{Exit: func(err error) { exited <- err }}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	begin := time.Now()
	if err := editor.Close(); err != nil {
		t.Error(err)
	}
	if took := time.Since(begin); took < 2*closeTimeout || took > 3*closeTimeout {
		t.Errorf("Close took %v, want a little over %v", took, 2*closeTimeout)
	}
	if err := <-exited; err == nil || !strings.Contains(err.Error(), "killed") {
		t.Errorf("exit error = %v, want killed", err)
	}
}

func TestCloseLeavesNoProcess(t *testing.T) {
	tests := map[string]string{
		"idle":             "",
		"with a prompt up": `:echo "a\nb\nc"<CR>`,
		"stuck in a loop":  ":while 1 | endwhile<CR>",
	}
	for name, keys := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := start(t, command)
			s.Input(keys)
			time.Sleep(50 * time.Millisecond)
			begin := time.Now()
			if err := s.Close(); err != nil {
				t.Error(err)
			}
			if took := time.Since(begin); took > 2*time.Second {
				t.Errorf("Close took %v", took)
			}
			if s.process.ProcessState == nil {
				t.Error("the process was not reaped")
			}
			_ = s.Close() // closing twice is fine
		})
	}
}
