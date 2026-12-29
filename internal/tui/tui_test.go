package tui

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"flat9.dev/nvsql/internal/app"
)

// Runs the real Bubble Tea loop with a fake terminal and the raw bytes that
// terminals send, both the old encoding and the newer Kitty one. This confirms
// that the key names in the keymap are the names Bubble Tea really produces.
func TestRunUnderstandsTerminalKeys(t *testing.T) {
	const ctrlW, ctrlQ = "\x17", "\x11"

	tests := []struct {
		name  string
		typed string
		want  string // appears on screen once the keys have worked
	}{
		{name: "letter", typed: ctrlW + "h", want: "SIDEBAR"},
		{name: "arrow", typed: ctrlW + "\x1b[D", want: "SIDEBAR"},
		{name: "ctrl held down", typed: ctrlW + "\x08", want: "SIDEBAR"},
		{name: "ctrl held down, down", typed: ctrlW + "\x0a", want: "RESULTS"},
		{name: "kitty", typed: "\x1b[119;5u" + "h", want: "SIDEBAR"},
		{name: "kitty, ctrl held down", typed: "\x1b[119;5u\x1b[106;5u", want: "RESULTS"},
		{name: "previous, ctrl held down", typed: ctrlW + "j" + ctrlW + "h" + ctrlW + "\x10" + ctrlW + "o", want: "results (zoomed)"},
		{name: "after a cancelled sequence", typed: ctrlW + "x" + ctrlW + "j", want: "RESULTS"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()

			input, keyboard := io.Pipe()
			defer func() { _ = keyboard.Close() }()
			screen := &watcher{want: tt.want, seen: make(chan struct{})}
			go func() {
				_, _ = keyboard.Write([]byte(tt.typed))
				select {
				case <-screen.seen:
					_, _ = keyboard.Write([]byte(ctrlQ))
				case <-ctx.Done():
				}
			}()

			var logs bytes.Buffer
			err := Run(ctx, app.New(), slog.New(slog.NewTextHandler(&logs, nil)),
				tea.WithInput(input), tea.WithOutput(screen), tea.WithWindowSize(80, 24))
			if err != nil {
				t.Fatalf("never saw %q: %v", tt.want, err)
			}
			if !strings.Contains(logs.String(), "app.Exit") {
				t.Errorf("the exit effect was not logged: %s", logs.String())
			}
		})
	}
}

// watcher closes seen once want has been written to it.
type watcher struct {
	want string
	seen chan struct{}
	text strings.Builder
	done bool
}

func (w *watcher) Write(p []byte) (int, error) {
	n, err := w.text.Write(p)
	if !w.done && strings.Contains(w.text.String(), w.want) {
		w.done = true
		close(w.seen)
	}
	return n, err
}
