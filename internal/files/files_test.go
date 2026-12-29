package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
)

func put(t *testing.T, path, text string, mode fs.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func content(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Error(err)
	}
	return string(text)
}

func names(t *testing.T, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	var list []string
	for _, entry := range entries {
		list = append(list, entry.Name())
	}
	return list
}

func write(t *testing.T, path, text string, replace bool) error {
	t.Helper()
	file, err := Create(path, replace)
	if err != nil {
		return err
	}
	defer file.Abort()
	if err := file.WriteString(text); err != nil {
		return err
	}
	return file.Commit()
}

func TestResolve(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	here := t.TempDir()
	t.Chdir(here)
	for path, want := range map[string]string{
		"~/a.csv": "/home/me/a.csv", "~": "/home/me", "/x/../a.csv": "/a.csv", "a.csv": here + "/a.csv", "": here, "~x/a": here + "/~x/a",
	} {
		if got, err := Resolve(path); err != nil || got != want {
			t.Errorf("%q: %q, %v; want %q", path, got, err, want)
		}
	}
}

func TestFolders(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"b", "a", ".hidden"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put(t, filepath.Join(dir, "file"), "", 0o600)
	for from, to := range map[string]string{"link": "a", "broken": "nowhere", "filelink": "file"} {
		if err := os.Symlink(to, filepath.Join(dir, from)); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := Folders(dir); err != nil || !reflect.DeepEqual(got, []string{".hidden", "a", "b", "link"}) {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := Folders(filepath.Join(dir, "gone")); err == nil {
		t.Error("a missing folder is fine")
	}
}

func TestWriting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.csv")
	if exists, err := Check(path); err != nil || exists || names(t, dir) != nil {
		t.Errorf("check: %v, %v, left %q", exists, err, names(t, dir))
	}
	file, err := Create(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.WriteString("half"); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Error("half a file has the name already")
	}
	file.Abort()
	if left := names(t, dir); left != nil {
		t.Errorf("left %q", left)
	}

	if err := write(t, path, "one", false); err != nil || content(t, path) != "one" {
		t.Errorf("new: %v", err)
	}
	if exists, err := Check(path); err != nil || !exists || content(t, path) != "one" {
		t.Errorf("check: %v, %v", exists, err)
	}
	if err := write(t, path, "two", false); !errors.Is(err, fs.ErrExist) || content(t, path) != "one" {
		t.Errorf("over another without asking: %v", err)
	}
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := write(t, path, "two", true); err != nil || content(t, path) != "two" {
		t.Errorf("replace: %v", err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", info.Mode())
	}
	if left := names(t, dir); !reflect.DeepEqual(left, []string{"a.csv"}) {
		t.Errorf("left %q", left)
	}
}

// Someone may put a file there while the rows are still coming.
func TestAFileAppearsMeanwhile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.csv")
	file, err := Create(path, false)
	if err != nil {
		t.Fatal(err)
	}
	put(t, path, "theirs", 0o600)
	if err := file.Commit(); !errors.Is(err, fs.ErrExist) || content(t, path) != "theirs" {
		t.Errorf("%v, now %q", err, content(t, path))
	}
	file.Abort()
	if left := names(t, filepath.Dir(path)); len(left) != 1 {
		t.Errorf("left %q", left)
	}
}

// A link keeps pointing to the file, which gets the new text.
func TestReplacingThroughALink(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	put(t, filepath.Join(other, "real.csv"), "old", 0o600)
	link := filepath.Join(dir, "a.csv")
	if err := os.Symlink(filepath.Join(other, "real.csv"), link); err != nil {
		t.Fatal(err)
	}
	if err := write(t, link, "new", true); err != nil || content(t, filepath.Join(other, "real.csv")) != "new" {
		t.Errorf("%v", err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&fs.ModeSymlink == 0 {
		t.Error("the link is gone")
	}
}

func TestPlacesThatDoNotWork(t *testing.T) {
	dir := t.TempDir()
	put(t, filepath.Join(dir, "file"), "x", 0o600)
	put(t, filepath.Join(dir, "protected.csv"), "x", 0o400)
	if err := os.Mkdir(filepath.Join(dir, "locked"), 0o500); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	places := []string{"gone/a.csv", "file/a.csv", "pipe", "."}
	if os.Getuid() != 0 { // root may write anywhere
		places = append(places, "protected.csv", "locked/a.csv")
	}
	for _, place := range places {
		if _, err := Check(filepath.Join(dir, place)); err == nil {
			t.Errorf("%s: check finds nothing wrong", place)
		}
		if err := write(t, filepath.Join(dir, place), "new", true); err == nil {
			t.Errorf("%s: written", place)
		}
	}
	if _, err := Check("/dev/null"); err == nil {
		t.Error("would replace a device")
	}
}
