// Package history keeps what ran in files, one for each connection. They hold
// SQL, so only their owner can read them.
package history

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/files"
)

const (
	// largestFile is when the older half goes, in bytes.
	largestFile = 8 << 20
	// mostEntries is how many Load returns.
	mostEntries = 2000
)

// Append adds entries to a file, one per line, and creates it if need be. Several
// programs may do so at once.
func Append(path string, entries []app.Entry) error {
	if err := appendTo(path, entries); err != nil {
		return fmt.Errorf("write history: %w", files.ReasonFirst(err))
	}
	return nil
}

func appendTo(path string, entries []app.Entry) error {
	var lines bytes.Buffer
	for _, entry := range entries {
		line, err := json.Marshal(entry)
		if err != nil {
			return err
		}
		lines.Write(append(line, '\n'))
	}
	if err := files.MakeOurs(filepath.Dir(path)); err != nil {
		return err
	}
	file, err := openLocked(path)
	if err != nil {
		return err
	}
	err = add(file, path, lines.Bytes())
	return errors.Join(err, file.Close()) // closing unlocks it too
}

// openLocked waits until nobody else writes to the file. By then it may have been
// replaced, so it looks again.
func openLocked(path string) (*os.File, error) {
	for {
		file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return nil, err
		}
		if err := lock(file); err != nil {
			_ = file.Close() // nothing was written
			return nil, err
		}
		ours, err := file.Stat()
		current, gone := os.Stat(path)
		if err == nil && gone == nil && os.SameFile(ours, current) {
			return file, nil
		}
		_ = file.Close() // nor here
	}
}

func lock(file *os.File) error {
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

func add(file *os.File, path string, lines []byte) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if size := info.Size(); size > 0 {
		last := make([]byte, 1)
		if _, err := file.ReadAt(last, size-1); err != nil {
			return err
		}
		if last[0] != '\n' { // cut off when the computer went down
			lines = append([]byte{'\n'}, lines...)
		}
	}
	if info.Size()+int64(len(lines)) <= largestFile {
		_, err := file.Write(lines)
		return err
	}
	return replace(file, path, lines)
}

// replace writes the newer half of a file and the new lines to a new one, which
// then takes its place. If anything goes wrong, the old one stays.
func replace(file *os.File, path string, lines []byte) error {
	text, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	kept := text[max(len(text)-largestFile/2, 0):]
	if len(kept) < len(text) { // it starts in the middle of a line
		_, kept, _ = bytes.Cut(kept, []byte{'\n'})
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".history-*") // only for the owner
	if err != nil {
		return err
	}
	_, err = temporary.Write(slices.Concat(kept, lines))
	if err = errors.Join(err, temporary.Sync(), temporary.Close()); err == nil { // the old one goes, so the new one has to be on the disk
		err = os.Rename(temporary.Name(), path)
	}
	if err != nil {
		_ = os.Remove(temporary.Name()) // the first problem is the one to report
	}
	return err
}

// Load returns the newest entries in a file, the oldest of them first. It skips
// what it can't read.
func Load(path string) ([]app.Entry, error) {
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read history: %w", err)
	}
	var entries []app.Entry
	for len(text) > 0 && len(entries) < mostEntries {
		start := bytes.LastIndexByte(text, '\n') + 1
		var entry app.Entry
		if json.Unmarshal(text[start:], &entry) == nil && entry != (app.Entry{}) {
			entries = append(entries, entry)
		}
		text = text[:max(start-1, 0)]
	}
	slices.Reverse(entries)
	return entries, nil
}
