package files

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/testkit"
)

// Half a file looks like a whole one, so there is none, and what was there stays.
func TestFullDisk(t *testing.T) {
	testkit.OnFullDisk(t, 100_000, func(t *testing.T) {
		folder := t.TempDir()
		old := filepath.Join(folder, "old.csv")
		put(t, old, "precious", 0o600)
		for _, size := range []int{100_001, 500_000} { // it fails at the end, or on the way there
			for _, path := range []string{old, filepath.Join(folder, "new.csv")} {
				err := write(t, path, strings.Repeat("x", size), true)
				if err == nil || strings.Contains(err.Error(), folder) {
					t.Errorf("%d bytes: %v", size, err)
				}
			}
		}
		if got := names(t, folder); !slices.Equal(got, []string{"old.csv"}) || content(t, old) != "precious" {
			t.Errorf("%v, %.20q", got, content(t, old))
		}
		if err := write(t, old, "fits", true); err != nil || content(t, old) != "fits" {
			t.Errorf("%v", err)
		}
	})
}

func TestReasonFirst(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	put(t, file, "", 0o600)
	if err := MakeOurs(filepath.Join(file, "sub")); err == nil || !strings.HasPrefix(err.Error(), "not a directory: ") {
		t.Errorf("%v", err)
	}
	if err := MakeOurs(filepath.Dir(file)); err != nil {
		t.Errorf("it is there: %v", err)
	}
}
