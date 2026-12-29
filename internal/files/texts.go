package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Text is a file with text.
type Text struct {
	Name    string
	Text    string
	Changed time.Time
	Err     error // why it couldn't be read
}

// Texts reads the files in a folder whose names have an ending, sorted by name,
// except hidden ones. A folder that isn't there has none.
func Texts(folder, ending string, largest int64) ([]Text, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, reason(err)
	}
	var texts []Text
	for _, entry := range entries {
		if name := entry.Name(); strings.HasSuffix(name, ending) && !strings.HasPrefix(name, ".") {
			texts = append(texts, readText(filepath.Join(folder, name), largest))
		}
	}
	return texts, nil
}

func readText(path string, largest int64) Text {
	text := Text{Name: filepath.Base(path)}
	info, err := os.Stat(path)
	if err != nil {
		text.Err = reason(err)
		return text
	}
	text.Changed = info.ModTime()
	switch {
	case !info.Mode().IsRegular(): // reading some of the others never ends
		text.Err = errors.New("not an ordinary file")
	case info.Size() > largest:
		text.Err = errors.New("too big")
	default:
		content, err := os.ReadFile(path)
		text.Text, text.Err = string(content), reason(err)
	}
	return text
}

// Remove deletes a file. One that is gone already is fine.
func Remove(path string) error {
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return reason(err)
	}
	return nil
}
