package tui

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"flat9.dev/nvsql/internal/app"
)

// Runs the real Bubble Tea loop with a fake terminal: size in, screen out,
// then a key press that has to travel through keymap, Update and Exit.
func TestRunDrawsThenQuitsOnKey(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	input, keyboard := io.Pipe()
	defer func() { _ = keyboard.Close() }()
	go func() { _, _ = keyboard.Write([]byte("q")) }()

	var screen bytes.Buffer
	err := Run(ctx, app.State{Version: "test", Usage: "how to use it"},
		tea.WithInput(input), tea.WithOutput(&screen), tea.WithWindowSize(60, 12))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	for _, want := range []string{"nvsql test", "how to use it"} {
		if !strings.Contains(screen.String(), want) {
			t.Errorf("screen does not contain %q: %q", want, screen.String())
		}
	}
}
