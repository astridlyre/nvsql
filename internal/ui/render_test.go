package ui

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/keymap"
)

var update = flag.Bool("update", false, "rewrite golden files")

func TestRender(t *testing.T) {
	const usage = "Usage: nvsql [options]\n\nOptions:\n  --example  an option"

	tests := []struct {
		golden string
		state  app.State
	}{
		{golden: "welcome", state: app.State{Version: "test", Usage: usage, Width: 50, Height: 12}},
		{golden: "smaller_than_content", state: app.State{Version: "test", Usage: usage, Width: 10, Height: 3}},
		{golden: "size_unknown", state: app.State{Version: "test", Usage: usage}},
	}

	for _, tt := range tests {
		t.Run(tt.golden, func(t *testing.T) {
			// Colours are stripped so golden files stay readable.
			got := ansi.Strip(Render(tt.state, keymap.Default))
			path := filepath.Join("testdata", tt.golden+".golden")

			if *update {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("got:\n%s\n\nwant:\n%s", got, want)
			}
		})
	}
}
