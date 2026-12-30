// Package logfile opens nvsql's log. The TUI owns the terminal, so logs go to
// a file.
package logfile

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"charm.land/log/v2"
)

// largest is the most a log may have when nvsql starts, in bytes.
const largest = 1 << 20

// Path returns where the log lives, following the XDG state directory rules.
// getenv is a parameter so that Path stays pure.
func Path(getenv func(string) string) (string, error) {
	if dir := getenv("XDG_STATE_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "nvsql", "nvsql.log"), nil
	}
	if home := getenv("HOME"); home != "" {
		return filepath.Join(home, ".local", "state", "nvsql", "nvsql.log"), nil
	}
	return "", errors.New("find log directory: neither XDG_STATE_HOME nor HOME is set")
}

// Open appends to the log at path, creating it if needed. Only the user can
// read it. A long one makes way for a new one, and stays until the next time.
func Open(path string) (*slog.Logger, io.Closer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, nil, fmt.Errorf("create log directory: %w", err)
	}
	if info, err := os.Stat(path); err == nil && info.Size() > largest {
		if err := os.Rename(path, path+".old"); err != nil {
			return nil, nil, fmt.Errorf("replace log: %w", err)
		}
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("open log: %w", err)
	}
	handler := log.NewWithOptions(file, log.Options{ReportTimestamp: true, TimeFormat: time.RFC3339})
	return slog.New(handler), file, nil
}
