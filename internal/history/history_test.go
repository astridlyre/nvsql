package history

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/app"
)

func texts(entries []app.Entry) string {
	var list []string
	for _, entry := range entries {
		list = append(list, entry.Statement)
	}
	return strings.Join(list, ",")
}

func TestComesBackAsItWas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "b.jsonl")
	if entries, err := Load(path); err != nil || entries != nil {
		t.Errorf("before anything ran: %v, %v", entries, err)
	}
	want := []app.Entry{
		{When: time.Date(2026, 5, 4, 3, 2, 1, 0, time.UTC), Statement: "select 'é\n\x00\"<'", Outcome: "1 row", Took: 1500 * time.Microsecond, Database: "shop", Batch: "x-1"},
		{When: time.Date(2026, 5, 4, 3, 2, 2, 0, time.UTC), LeftOut: "too long", Outcome: "failed"},
	}
	for i := range want {
		if err := Append(path, want[i:i+1]); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Load(path)
	for i := range got {
		got[i].When = got[i].When.UTC()
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
	for path, want := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v, %v", path, info.Mode(), err)
		}
	}
}

func TestSurvivesDamage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(Append(path, []app.Entry{{Statement: "one"}, {Statement: "two"}}))
	text, err := os.ReadFile(path)
	must(err)
	// The computer went down halfway through the second.
	must(os.WriteFile(path, append([]byte("nonsense\n\n"), text[:len(text)-9]...), 0o600))
	must(Append(path, []app.Entry{{Statement: "three"}}))
	if got, err := Load(path); err != nil || texts(got) != "one,three" {
		t.Errorf("got %q, %v", texts(got), err)
	}
	if err := Append("/dev/null/x", []app.Entry{{}}); err == nil {
		t.Error("no error for a path that can't be")
	}
}

func TestStaysSmall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x")
	big := strings.Repeat("x", 60<<10)
	for i := range 300 { // 18 MB
		if err := Append(path, []app.Entry{{Statement: fmt.Sprint(i, " ", big)}}); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() > largestFile+1<<20 || info.Mode().Perm() != 0o600 {
		t.Errorf("%d MB, %v, %v", info.Size()>>20, info.Mode(), err)
	}
	entries, err := Load(path)
	if err != nil || len(entries) == 0 || !strings.HasPrefix(entries[len(entries)-1].Statement, "299 ") {
		t.Fatalf("%d entries, %v", len(entries), err)
	}
	var many []app.Entry
	for i := range mostEntries + 50 {
		many = append(many, app.Entry{Statement: fmt.Sprint(i)})
	}
	if err := Append(path, many); err != nil {
		t.Fatal(err)
	}
	if entries, _ = Load(path); len(entries) != mostEntries || entries[0].Statement != "50" {
		t.Errorf("%d entries from %q", len(entries), entries[0].Statement)
	}
}

// Two windows of nvsql may share a connection. While one of them cuts the file, the
// other must not lose anything: what is left has no gaps.
func TestTwoAtOnce(t *testing.T) {
	const each = 250 // 60 KB, so that the file is cut several times
	path := filepath.Join(t.TempDir(), "x")
	big := strings.Repeat("y", 60<<10)
	var both sync.WaitGroup
	for writer := range 2 {
		both.Go(func() {
			for i := range each {
				if err := Append(path, []app.Entry{{Statement: big, Database: fmt.Sprint(writer), Took: time.Duration(i)}}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	both.Wait()
	entries, err := Load(path)
	if err != nil || len(entries) < 50 {
		t.Fatalf("%d entries, %v", len(entries), err)
	}
	next := map[string]time.Duration{}
	for _, entry := range entries {
		if want, seen := next[entry.Database]; seen && entry.Took != want {
			t.Fatalf("writer %s: %d comes after %d", entry.Database, entry.Took, want-1)
		}
		next[entry.Database] = entry.Took + 1
	}
	for writer, i := range next {
		if i != each {
			t.Errorf("writer %s: the last one is %d", writer, i-1)
		}
	}
}
