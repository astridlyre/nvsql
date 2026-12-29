package nvim

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// The Neovims of the tests keep their undo files and the like away from the
// user's own.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "nvsql-state-")
	if err == nil { // without its own folder there, Neovim logs to the current one
		err = errors.Join(os.Mkdir(filepath.Join(dir, "nvim"), 0o700), os.Setenv("XDG_STATE_HOME", dir))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
