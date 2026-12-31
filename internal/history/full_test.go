package history

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/testkit"
)

// An entry that doesn't fit costs none of the others, not even the next one.
func TestFullDisk(t *testing.T) {
	const limit = 100_000
	testkit.OnFullDisk(t, limit, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "x.jsonl")
		big := app.Entry{Statement: strings.Repeat("x", 30_000)}
		kept := 0
		for range 10 {
			if Append(path, []app.Entry{big}) == nil {
				kept++
			}
		}
		if kept != 3 {
			t.Fatalf("%d entries fit", kept)
		}
		if entries, err := Load(path); err != nil || len(entries) != kept {
			t.Errorf("%d entries, %v", len(entries), err)
		}
		// Somebody makes room.
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, text[len(text)-50_000:], 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Append(path, []app.Entry{{Statement: "select 1"}}); err != nil {
			t.Fatal(err)
		}
		if entries, err := Load(path); err != nil || len(entries) != 2 || entries[1].Statement != "select 1" {
			t.Errorf("%d entries, %v", len(entries), err)
		}
	})
}

// When the old half is to go, there may be no room for the new file.
func TestNoRoomToShorten(t *testing.T) {
	testkit.OnFullDisk(t, largestFile/4, func(t *testing.T) {
		folder := t.TempDir()
		path := filepath.Join(folder, "x.jsonl")
		if err := os.WriteFile(path, []byte("{\"Statement\":\"select 1\"}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		file, err := openLocked(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := replace(file, path, []byte(strings.Repeat("x", largestFile/2))); err == nil {
			t.Error("it says that it fits")
		}
		if err := file.Close(); err != nil {
			t.Error(err)
		}
		entries, err := Load(path)
		if left, _ := os.ReadDir(folder); err != nil || len(entries) != 1 || len(left) != 1 {
			t.Errorf("%v, %v, %v", entries, left, err)
		}
	})
}
