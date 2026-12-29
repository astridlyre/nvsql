// Package clipboard puts text on the clipboard of the desktop, with whichever
// program is there for it.
package clipboard

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Clipboard is the command that reads the text from its standard input. It is
// empty where there is no such program, for example over SSH.
type Clipboard []string

// tools are tried in this order. One that needs a display is of no use without
// the variable that names it.
var tools = []struct {
	display string
	command Clipboard
}{
	// Without a type wl-copy guesses one, and few programs paste, say, JSON.
	{"WAYLAND_DISPLAY", Clipboard{"wl-copy", "--type", "text/plain"}},
	{"DISPLAY", Clipboard{"xclip", "-selection", "clipboard"}},
	{"DISPLAY", Clipboard{"xsel", "--clipboard", "--input"}},
	{"", Clipboard{"pbcopy"}},
}

// Find looks for a program that fits the desktop.
func Find(getenv func(string) string, lookPath func(string) (string, error)) Clipboard {
	for _, tool := range tools {
		if tool.display != "" && getenv(tool.display) == "" {
			continue
		}
		if _, err := lookPath(tool.command[0]); err == nil {
			return tool.command
		}
	}
	return nil
}

// Copy replaces what is on the clipboard.
func (c Clipboard) Copy(ctx context.Context, text string) error {
	command := exec.CommandContext(ctx, c[0], c[1:]...)
	command.Stdin = strings.NewReader(text)
	command.WaitDelay = time.Second
	// Its output is not collected: these programs leave a process behind that
	// holds on to it, and we would wait for that one.
	if err := command.Run(); err != nil {
		return fmt.Errorf("%s: %w", c[0], err)
	}
	return nil
}
