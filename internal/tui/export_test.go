package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/export"
)

// withRows has run a statement, with the focus on its rows.
func withRows(t *testing.T, fake *fakeDB, statement string) *terminal {
	t.Helper()
	term := ready(t, fake)
	term.typeKeys("i" + statement + esc)
	term.waitFor(statement)
	term.typeKeys("\r")
	term.waitFor("hello")
	term.typeKeys(ctrlW + "j")
	term.waitFor("e export")
	return term
}

func read(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Error(err)
	}
	return string(text)
}

func TestExportingAResult(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "reports"), 0o755); err != nil {
		t.Fatal(err)
	}
	fake := &fakeDB{}
	term := withRows(t, fake, "rows")
	term.typeKeys("ej")
	term.waitFor("Export 1 row as JSON to")
	term.typeKeys(dir + "/re\t")
	term.waitFor("reports/.json")
	term.typeKeys("day\r")
	path := filepath.Join(dir, "reports", "day.json")
	term.waitFor("Exported 1 row to")
	if got := read(t, path); got != "[\n{\"greeting\":\"hello\"}\n]\n" {
		t.Errorf("%q", got)
	}
	if fake.saw("stream")("") {
		t.Error("asked the database again")
	}

	term.typeKeys("ev" + strings.TrimSuffix(path, "json") + "\x05\x7f\x7f\x7f\x7fjson\r")
	term.waitFor("Replace ")
	term.typeKeys("n\x1b")
	term.waitFor("y copy")
	if got := read(t, path); !strings.HasPrefix(got, "[") {
		t.Errorf("replaced: %q", got)
	}
	term.typeKeys("ev" + dir + "/gone/x\r")
	term.waitFor("there is no folder")
}

func TestExportingAllRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "all.csv")
	fake := &fakeDB{}
	term := withRows(t, fake, "many")
	term.waitFor("first 1 of 5,000 rows")
	term.typeKeys("ev")
	term.waitFor("Export 5,000 rows as CSV to")
	term.typeKeys(strings.TrimSuffix(path, ".csv") + "\r")
	term.waitFor("Exported 5,000 rows to")
	if got := read(t, path); !strings.HasPrefix(got, "n\n0\n1\n") || !strings.HasSuffix(got, "\n4999\n") || strings.Count(got, "\n") != 5001 {
		t.Errorf("%d lines", strings.Count(got, "\n"))
	}
	if logs := term.logs.String(); strings.Contains(logs, "all.csv") || strings.Contains(logs, "many") {
		t.Errorf("the log says too much:\n%s", logs)
	}
}

// Meanwhile one sees how far it is, though it is only the clock that asks.
func TestExportProgressEndToEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x")
	term := withRows(t, &fakeDB{}, "slowly")
	term.typeKeys("ev" + path + "\r")
	term.waitFor("rows so far, ctrl+c cancels")
	first := 0
	term.wait("a number", func(s string) bool { first = soFar(s); return first > 0 })
	term.wait("more rows", func(s string) bool { return soFar(s) > first })
	term.typeKeys("\x03")
	term.waitFor("Export cancelled")
}

// soFar is the number of rows that the heading shows.
func soFar(screen string) int {
	before, _, found := strings.Cut(screen, " rows so far")
	if !found {
		return 0
	}
	rows, _ := strconv.Atoi(strings.ReplaceAll(before[strings.LastIndex(before, " ")+1:], ",", ""))
	return rows
}

// Whatever ends an export early leaves neither a file nor a busy session.
func TestExportsThatEndEarly(t *testing.T) {
	for name, end := range map[string]string{"cancelled": "\x03", "switched": ctrlW + "h-j\r", "quit": ctrlW + "h" + ctrlQ + ctrlW + ":qa!\r"} {
		t.Run(name, func(t *testing.T) {
			dir, fake := t.TempDir(), &fakeDB{}
			term := withRows(t, fake, "slowly")
			term.wait("the count", fake.saw("count slowly"))
			term.typeKeys("ev" + dir + "/x\r")
			term.waitFor("exporting, ") // and then how far it is
			term.wait("the export, after the count", fake.saw("counted no more\nguard on\nstream slowly"))
			term.typeKeys(end)
			switch name {
			case "cancelled":
				term.waitFor("Export cancelled")
				term.typeKeys(ctrlW + "k\r")
				term.wait("another run", fake.saw("stopped work\nguard off\nrun slowly"))
			default:
				term.wait("the end", fake.sawInOrder("stopped work", "guard off", "close work")) // while another one opens
			}
			if name == "quit" {
				term.waitForExit()
			}
			if left, err := os.ReadDir(dir); err != nil || len(left) > 0 {
				t.Errorf("left %v, %v", left, err)
			}
		})
	}
}

// What the user runs comes before the count.
func TestCountingGivesWay(t *testing.T) {
	fake := &fakeDB{}
	term := withRows(t, fake, "slowly")
	term.wait("the count", fake.saw("count slowly"))
	term.typeKeys(ctrlW + "k\r")
	term.wait("the next run", fake.saw("counted no more\nrun slowly"))
	term.wait("its count", fake.saw("run slowly\ncount slowly"))
	term.typeKeys(ctrlW + "h" + ctrlQ + ctrlW + ":qa!\r")
	term.wait("the end", fake.saw("counted no more\nclose work"))
}

// An export of rows we have belongs to no connection. Quitting has to stop it
// all the same, and give it time to clean up.
func TestQuittingWaitsForEveryExport(t *testing.T) {
	sh := &shell{jobs: map[slot]*job{}, stopLoading: func() {}}
	ctx, _, end := sh.begin(exports, 1, 0)
	cleaned := make(chan struct{})
	go func() {
		<-ctx.Done()
		time.Sleep(20 * time.Millisecond)
		close(cleaned)
		end()
	}()
	sh.closeConnections()
	select {
	case <-cleaned:
	default:
		t.Error("left before the export had ended")
	}
}

// Rows that are still on their way after a cancel are not worth writing.
func TestNothingIsWrittenAfterACancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	path := filepath.Join(t.TempDir(), "x.csv")
	result := db.Result{Columns: []string{"a"}, Rows: make([][]db.Value, 10)}
	var progress written
	_, err := writeRows(ctx, app.Export{Path: path, Format: export.CSVFile}, func(ctx context.Context, sink db.Sink) error {
		if err := stored(result)(ctx, sink); err != nil {
			return err
		}
		cancel()
		return stored(result)(ctx, db.Sink{Columns: func([]string) error { return nil }, Row: sink.Row})
	}, &progress)
	written := progress.rows.Load()
	if !errors.Is(err, context.Canceled) || written != 10 {
		t.Errorf("%d rows, %v", written, err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the file is there")
	}
}
