package tui

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/app"
)

type fakeClipboard struct {
	mu   sync.Mutex
	text []string
	wait map[string]time.Duration
	err  error
}

func (f *fakeClipboard) Copy(_ context.Context, text string) error {
	time.Sleep(f.wait[text])
	f.mu.Lock()
	defer f.mu.Unlock()
	f.text = append(f.text, text)
	return f.err
}

// withResult shows one row, with the focus on it.
func withResult(t *testing.T, clipboard Clipboard) *terminal {
	t.Helper()
	term := openConfigured(t, &fakeDB{}, fakePasswords{"work": "letmein"}, Config{Clipboard: clipboard})
	term.typeKeys("\r")
	term.waitForConnection("work")
	term.typeKeys(ctrlW + "l")
	term.waitFor("enter run")
	term.typeKeys("irows" + esc)
	term.waitFor("rows")
	term.typeKeys("\r")
	term.waitFor("hello")
	term.typeKeys(ctrlW + "j")
	term.waitFor("y copy")
	return term
}

func TestCopying(t *testing.T) {
	clipboard := &fakeClipboard{}
	term := withResult(t, clipboard)
	term.typeKeys("yc")
	term.waitFor("Copied greeting.")
	if len(clipboard.text) != 1 || clipboard.text[0] != "hello" {
		t.Errorf("copied %q", clipboard.text)
	}
	if strings.Contains(term.logs.String(), "hello") {
		t.Errorf("the log contains the value:\n%s", term.logs)
	}
}

func TestCopyingFails(t *testing.T) {
	term := withResult(t, &fakeClipboard{err: errors.New("no display")})
	term.typeKeys("yc")
	term.waitFor("Not copied. no display")
}

// What is missing has to reach the user on every way.
func TestCopyingSaysWhatIsMissing(t *testing.T) {
	for name, clipboard := range map[string]Clipboard{"a program": &fakeClipboard{}, "the terminal": nil} {
		s := &shell{config: Config{Clipboard: clipboard}}
		effect := app.Copy{What: "a part", Text: "x", Rest: "There is more."}
		if got := s.copied(effect); got.What != effect.What || got.Rest != effect.Rest || got.Unsure != (clipboard == nil) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// Over SSH only the terminal can reach the clipboard.
func TestTheTerminalCopies(t *testing.T) {
	term := withResult(t, nil)
	term.typeKeys("yc")
	term.waitFor("Asked the terminal to copy greeting")
	term.wait("the request", func(string) bool {
		term.screen.mu.Lock()
		defer term.screen.mu.Unlock()
		return strings.Contains(term.screen.raw.String(), "\x1b]52;c;"+base64.StdEncoding.EncodeToString([]byte("hello")))
	})
}

// Commands run at the same time, but the last copy has to win.
func TestTheLastCopyWins(t *testing.T) {
	clipboard := &fakeClipboard{wait: map[string]time.Duration{"first": 50 * time.Millisecond}}
	s := &shell{config: Config{Clipboard: clipboard}}
	var running sync.WaitGroup
	for _, text := range []string{"first", "second", "third"} {
		command := s.copy(app.Copy{Text: text})
		if command == nil {
			t.Fatal("nothing to do")
		}
		running.Go(func() { command() })
		time.Sleep(5 * time.Millisecond)
	}
	running.Wait()
	if len(clipboard.text) == 0 || clipboard.text[len(clipboard.text)-1] != "third" {
		t.Errorf("copied %q", clipboard.text)
	}
}
