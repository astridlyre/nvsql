package tui

import (
	"bytes"
	"context"
	"fmt"
	"image/color"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	vt "charm.land/cvt"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/theme"
)

const (
	ctrlW = "\x17"
	ctrlQ = "\x11"
	esc   = "\x1b"
)

var neovim = []string{"nvim", "--embed", "--clean", "-n"} // see nvim_test.go

// terminal runs the whole app, real Neovim included, inside a terminal
// emulator. Tests type raw bytes and look at the resulting screen.
type terminal struct {
	hangUp   func() // what closing the window does
	t        *testing.T
	screen   *lockedScreen
	keyboard io.Writer
	done     chan error
	logs     *bytes.Buffer
}

func open(t *testing.T, state app.State, config Config) *terminal {
	t.Helper()
	t.TempDir() // what comes first is cleaned up last: no folder of the test may go while Neovim writes to it
	ctx, cancel := context.WithCancel(t.Context())
	input, keyboard := io.Pipe()
	term := &terminal{t: t, hangUp: cancel, screen: &lockedScreen{emulator: vt.NewEmulator(80, 24)}, keyboard: keyboard, done: make(chan error, 1), logs: &bytes.Buffer{}}
	go func() { _, _ = io.Copy(io.Discard, term.screen.emulator) }() // answers to queries nobody waits for

	config.Logger = slog.New(slog.NewTextHandler(term.logs, nil))

	finished := make(chan struct{})
	go func() {
		defer close(finished)
		term.done <- Run(ctx, state, config,
			tea.WithColorProfile(colorprofile.TrueColor), tea.WithInput(input), tea.WithOutput(term.screen), tea.WithWindowSize(80, 24))
	}()
	t.Cleanup(func() {
		cancel()
		_ = keyboard.Close()
		<-finished
	})
	return term
}

// lockedScreen is an emulator that can be read while the app writes to it.
type lockedScreen struct {
	mu       sync.Mutex
	raw      bytes.Buffer // everything the app wrote
	emulator *vt.Emulator
}

// Write does what the kernel does for a terminal: it turns \n into \r\n.
// Bubble Tea counts on that when its input is not a real terminal.
func (l *lockedScreen) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = l.raw.Write(p)
	_, err := l.emulator.Write(bytes.ReplaceAll(p, []byte("\n"), []byte("\r\n")))
	return len(p), err
}

func (l *lockedScreen) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.emulator.String()
}

type cursor struct {
	x, y   int
	style  vt.CursorStyle
	hidden bool
}

func (l *lockedScreen) cursor() cursor {
	l.mu.Lock()
	defer l.mu.Unlock()
	at := l.emulator.CursorPosition()
	style, _ := l.emulator.CursorStyle()
	return cursor{x: at.X, y: at.Y, style: style, hidden: l.emulator.CursorHidden()}
}

func openNeovim(t *testing.T) *terminal {
	t.Helper()
	term := open(t, app.New(), Config{Editor: neovim})
	term.waitFor("[No Name]")
	term.typeKeys(ctrlW + "l")
	term.waitFor("enter run")
	return term
}

func (term *terminal) typeKeys(bytes string) { _, _ = term.keyboard.Write([]byte(bytes)) }

// patience only matters to a test that fails, or on a very busy machine.
const patience = 10 * time.Second

func (term *terminal) waitFor(want string) {
	term.t.Helper()
	term.wait(want, func(screen string) bool { return strings.Contains(screen, want) })
}

// waitForConnection waits until the sidebar has the name of the connection as its
// title. That is on the second line, below some space.
func (term *terminal) waitForConnection(name string) {
	term.t.Helper()
	term.wait("a connection to "+name, func(screen string) bool { return title(screen) == name })
}

func title(screen string) string {
	lines := strings.Split(screen, "\n")
	if len(lines) < 2 {
		return ""
	}
	title, _, _ := strings.Cut(lines[1], "│")
	return strings.TrimSpace(title)
}

func (term *terminal) wait(what string, ok func(screen string) bool) {
	term.t.Helper()
	for deadline := time.Now().Add(patience); !ok(term.screen.String()); time.Sleep(3 * time.Millisecond) {
		if time.Now().After(deadline) {
			term.t.Fatalf("never saw %s:\n%s", what, term.screen.String())
		}
	}
}

func (term *terminal) waitForExit() {
	term.t.Helper()
	select {
	case err := <-term.done:
		if err != nil {
			term.t.Fatalf("Run() error = %v", err)
		}
	case <-time.After(patience):
		term.t.Fatalf("did not exit:\n%s", term.screen.String())
	}
}

// The raw bytes that terminals send, in both the old encoding and the newer
// Kitty one, must end up as the keys the keymap knows.
func TestTerminalKeysMoveBetweenPanes(t *testing.T) {
	const resultsZoomed = "\n─ results ─" // at the left edge
	tests := []struct{ name, typed, want string }{
		{name: "letter", typed: ctrlW + "h", want: "enter connect"},
		{name: "arrow", typed: ctrlW + "\x1b[D", want: "enter connect"},
		{name: "ctrl held down", typed: ctrlW + "\x08", want: "enter connect"},
		{name: "ctrl held down, down", typed: ctrlW + "\x0a" + ctrlW + "o", want: resultsZoomed},
		{name: "kitty", typed: "\x1b[119;5u" + "h", want: "enter connect"},
		{name: "kitty, ctrl held down", typed: "\x1b[119;5u\x1b[106;5u" + ctrlW + "o", want: resultsZoomed},
		{name: "previous, ctrl held down", typed: ctrlW + "j" + ctrlW + "h" + ctrlW + "\x10" + ctrlW + "o", want: resultsZoomed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			term := openNeovim(t)
			term.typeKeys(tt.typed)
			term.wait(tt.want, func(screen string) bool { return strings.Contains("\n"+screen, tt.want) })
		})
	}
}

func TestEditingInTheQueryPane(t *testing.T) {
	term := openNeovim(t)

	term.typeKeys("iSELECT 1; -- 日本")
	term.waitFor("SELECT 1; -- 日本")
	term.waitFor("-- INSERT --")
	// Sidebar, space, the narrow characters, then two wide ones.
	term.wait("the cursor after the text", func(string) bool {
		want := cursor{x: 24 + 2 + len("SELECT 1; -- ") + 4, y: 1, style: vt.CursorBar}
		return term.screen.cursor() == want
	})

	// ctrl+w deletes a word while typing.
	term.typeKeys("x" + ctrlW + ctrlW)
	term.wait("the word deleted", func(s string) bool { return strings.Contains(s, "SELECT 1;") && !strings.Contains(s, "日本") })

	// Bracketed paste is literal, even when it looks like keys.
	term.typeKeys("\x1b[200~pasted <Esc>dd\x1b[201~")
	term.waitFor("pasted <Esc>dd")

	term.typeKeys(esc)
	term.wait("normal mode", func(s string) bool {
		return !strings.Contains(s, "-- INSERT --") && strings.Contains(s, "enter run")
	})
	term.typeKeys(ctrlW + "h")
	term.waitFor("enter connect")
	term.wait("a hidden cursor", func(string) bool { return term.screen.cursor().hidden })

	// Unsaved text: Neovim must get the chance to object.
	term.typeKeys(ctrlQ)
	term.waitFor("E37")
	select {
	case err := <-term.done:
		t.Fatalf("quit despite unsaved text (error %v)", err)
	default:
	}
}

func TestQuitFromTheSidebar(t *testing.T) {
	for name, keys := range map[string]string{"ctrl+q": ctrlQ, "command line": ":qa\r"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			term := openNeovim(t)
			term.typeKeys(ctrlW + "h" + keys)
			term.waitForExit()
			if !strings.Contains(term.logs.String(), "app.Exit") {
				t.Errorf("the exit was not logged: %s", term.logs)
			}
		})
	}
}

// Keys can spell a password, one log line at a time. So the log may hold only
// lines we know, however little an unknown one seems to say.
func TestLogsHoldNoTypedText(t *testing.T) {
	term := openNeovim(t)
	term.typeKeys("ihunter2")
	term.waitFor("hunter2")
	term.typeKeys("\x1b[200~s3cret\x1b[201~")
	term.waitFor("s3cret")
	term.typeKeys(esc)
	term.wait("normal mode", func(s string) bool { return !strings.Contains(s, "-- INSERT --") })
	term.typeKeys(":qa!\r")
	term.waitForExit()

	var messages []string
	for line := range strings.Lines(term.logs.String()) {
		_, message, _ := strings.Cut(strings.TrimSpace(line), "msg=")
		messages = append(messages, message)
	}
	want := []string{"effect type=app.StartEditor", "effect type=app.Exit"}
	if !slices.Equal(messages, want) {
		t.Errorf("log = %q, want %q", messages, want)
	}
}

// Neovim reports its splits a moment after they change, so this types at a
// human pace. TestSplitsAreReported covers the reports themselves.
func TestSplitsComeBeforePanes(t *testing.T) {
	term := openNeovim(t)
	pause := func() { time.Sleep(300 * time.Millisecond) }
	for _, keys := range []string{":vsplit left.sql\r", ctrlW + "l", ctrlW + "h"} {
		term.typeKeys(keys)
		pause()
	}
	if screen := term.screen.String(); !strings.Contains(screen, "left.sql") || !strings.Contains(screen, "enter run") {
		t.Fatalf("left the query pane too early:\n%s", screen)
	}
	term.typeKeys(ctrlW + "h")
	term.waitFor("enter connect")
}

func TestWithoutNeovim(t *testing.T) {
	term := open(t, app.New(), Config{Editor: []string{"no-such-editor"}})
	term.waitFor("no-such-editor")
	term.typeKeys(ctrlW + "l")
	term.waitFor("enter restart")
	term.typeKeys(ctrlQ)
	term.waitForExit()
}

// The theme must reach the terminal, the panes and Neovim.
func TestThemeEverywhere(t *testing.T) {
	state := app.New()
	color := func(rgb uint32) theme.Color { return theme.Color{Kind: theme.RGB, Value: rgb} }
	state.Theme = theme.Theme{Background: color(0x102030), Looks: map[theme.Role]theme.Look{
		theme.Line: {Foreground: color(0x112233)}, theme.Error: {Foreground: color(0x445566)},
	}}
	term := open(t, state, Config{Editor: append(slices.Clone(neovim), "-c", "lua require('nvsql.config')")})
	term.waitFor("enter connect")
	term.typeKeys(ctrlW + "l")
	term.waitFor("enter run")
	term.typeKeys(":nonsense\r")
	term.waitFor("E492")
	for x, want := range map[cursor]string{{x: 23, y: 0}: "#112233", {x: 26, y: 22}: "#445566"} {
		term.wait("the colour "+want, func(string) bool { return term.screen.foreground(x.x, x.y) == want })
	}
	term.wait("the background", func(string) bool { return term.screen.background() == "#102030" })
}

func (l *lockedScreen) foreground(x, y int) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	cell := l.emulator.CellAt(x, y)
	if cell == nil {
		return ""
	}
	return hex(cell.Style.Fg)
}

func (l *lockedScreen) background() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return hex(l.emulator.BackgroundColor())
}

func hex(c color.Color) string {
	if c == nil {
		return ""
	}
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

// The page must cover Neovim and give it back unharmed.
func TestAllKeys(t *testing.T) {
	term := openNeovim(t)
	term.typeKeys("ihello" + esc)
	term.wait("normal mode", func(s string) bool { return strings.Contains(s, "hello") && strings.Contains(s, "enter run") })
	term.typeKeys(ctrlW + "?")
	term.wait("the page", func(s string) bool { return strings.Contains(s, "half page") && !strings.Contains(s, "hello") })
	term.typeKeys("x")
	term.wait("the text, without the key that closed the page", func(s string) bool {
		return strings.Contains(s, "hello") && !strings.Contains(s, "half page")
	})
}

// With the palette, Neovim must use the terminal's palette like the panes do.
func TestPaletteColoursByDefault(t *testing.T) {
	term := open(t, app.New(), Config{Editor: append(slices.Clone(neovim), "-c", "lua require('nvsql.config')")})
	term.waitFor("enter connect")
	term.typeKeys(ctrlW + "l")
	term.waitFor("enter run")
	term.typeKeys(":nonsense\r")
	term.waitFor("E492")
	term.wait("the terminal's red", func(string) bool {
		term.screen.mu.Lock()
		defer term.screen.mu.Unlock()
		cell := term.screen.emulator.CellAt(26, 22)
		return cell != nil && cell.Style.Fg == ansi.Red
	})
}

// Neovim may fail to start, and whatever the core sends before it hears of that
// must not crash the app.
func TestNoEditorToTalkTo(t *testing.T) {
	sh := &shell{config: Config{Logger: slog.New(slog.DiscardHandler), Editor: []string{"/no/such/editor"}}}
	sh.perform(app.StartEditor{Size: app.Size{Width: 10, Height: 10}})
	for _, effect := range []app.Effect{
		app.SendKeys{Keys: "x"}, app.PasteText{Text: "x"}, app.ResizeEditor{Size: app.Size{Width: 9, Height: 9}},
		app.OpenQueries{Path: "x.sql"}, app.ShowDefinition{Name: "x", Text: "x"}, app.OfferCompletions{ID: 1},
	} {
		t.Run(fmt.Sprintf("%T", effect), func(t *testing.T) {
			defer func() {
				if problem := recover(); problem != nil {
					t.Error(problem)
				}
			}()
			sh.perform(effect)
		})
	}
}
