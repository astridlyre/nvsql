// Package files looks around in the file system and writes files that are
// either complete or not there.
package files

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Resolve returns the full path for one that a user typed, which may start with
// ~/ or be relative to where nvsql was started.
func Resolve(path string) (string, error) {
	if rest, ok := strings.CutPrefix(path, "~"); ok && (rest == "" || rest[0] == '/') {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, rest), nil
	}
	return filepath.Abs(path)
}

// Folders returns the names of the folders in a folder, sorted.
func Folders(path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, reason(err)
	}
	var names []string
	for _, entry := range entries {
		folder := entry.IsDir()
		if entry.Type()&fs.ModeSymlink != 0 {
			info, err := os.Stat(filepath.Join(path, entry.Name()))
			folder = err == nil && info.IsDir()
		}
		if folder {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// Check finds out whether a file can be written, without changing anything, and
// whether there is one already.
func Check(path string) (exists bool, err error) {
	file, err := Create(path, true)
	if err != nil {
		return false, err
	}
	file.Abort()
	return file.replaces, nil
}

// File is a new file that takes its place only once it is complete.
type File struct {
	buffer   *bufio.Writer
	file     *os.File
	path     string
	replaces bool // there was one when we began
	may      bool // it may take the place of another
	done     bool
}

// Create starts a file. If there is one already, it stays as it is until
// Commit; without replace that is an error.
func Create(path string, replace bool) (*File, error) {
	mode, replaces := fs.FileMode(0o666), false
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, reason(err)
	case info.IsDir():
		return nil, errors.New("that is a folder")
	case !info.Mode().IsRegular():
		return nil, errors.New("that is not an ordinary file")
	case !replace:
		return nil, fs.ErrExist
	default:
		mode, replaces = info.Mode().Perm(), true
		if path, err = filepath.EvalSymlinks(path); err != nil {
			return nil, reason(err)
		}
		// Renaming would get around a file being protected.
		old, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return nil, reason(err)
		}
		_ = old.Close() // nothing was written
	}
	file, err := createNear(path, mode)
	if err != nil {
		return nil, err
	}
	if replaces { // what the user set counts, whatever is usual for new files
		if err := file.Chmod(mode); err != nil {
			_, _ = file.Close(), os.Remove(file.Name()) // the first problem is the one to report
			return nil, reason(err)
		}
	}
	return &File{buffer: bufio.NewWriterSize(file, 1<<16), file: file, path: path, replaces: replaces, may: replace}, nil
}

// createNear creates a hidden file in the same folder, so that renaming it is
// all that is left to do.
func createNear(path string, mode fs.FileMode) (*os.File, error) {
	folder := filepath.Dir(path)
	for try := 0; ; try++ {
		name := filepath.Join(folder, fmt.Sprintf(".nvsql-%d-%d.part", os.Getpid(), try))
		file, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		switch {
		case err == nil:
			return file, nil
		case errors.Is(err, fs.ErrExist) && try < 1000:
			continue
		case errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("there is no folder %s", folder)
		}
		return nil, reason(err)
	}
}

// WriteString adds to the file.
func (f *File) WriteString(text string) error {
	_, err := f.buffer.WriteString(text)
	return reason(err)
}

// Commit puts the file in its place.
func (f *File) Commit() error {
	defer f.Abort()
	if err := errors.Join(f.buffer.Flush(), f.file.Sync(), f.file.Close()); err != nil {
		return reason(err)
	}
	if !f.may {
		if _, err := os.Lstat(f.path); !errors.Is(err, fs.ErrNotExist) {
			return fs.ErrExist
		}
	}
	if err := os.Rename(f.file.Name(), f.path); err != nil {
		return reason(err)
	}
	f.done = true
	return nil
}

// Abort throws it away. After Commit it does nothing. If that fails, a hidden file stays,
// and whoever aborts has a problem to report already.
func (f *File) Abort() {
	if f.done {
		return
	}
	f.done = true
	_ = f.file.Close()
	_ = os.Remove(f.file.Name())
}

// MakeOurs creates one of our own folders, which only the user can look into.
func MakeOurs(folder string) error { return ReasonFirst(os.MkdirAll(folder, 0o700)) }

// ReasonFirst puts the path of an error last: there is little room for a message, and a
// long path would leave none for the reason.
func ReasonFirst(err error) error {
	var problem *fs.PathError
	if errors.As(err, &problem) {
		return fmt.Errorf("%w: %s", problem.Err, problem.Path)
	}
	return err
}

// reason leaves out the path, which the user has just typed, and may not know:
// that of the hidden file.
func reason(err error) error {
	if err == nil {
		return nil
	}
	var path *fs.PathError
	var link *os.LinkError
	switch {
	case errors.As(err, &path):
		return path.Err
	case errors.As(err, &link):
		return link.Err
	}
	return err
}
