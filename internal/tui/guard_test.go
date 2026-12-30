package tui

import (
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/export"
)

// What nvsql runs by itself is guarded, and what the user runs isn't: a mistake of theirs
// has to do what it does everywhere.
func TestOnlyOurOwnIsGuarded(t *testing.T) {
	for name, tt := range map[string]struct {
		run  func(*shell) any
		want []string
	}{
		"the user's": {func(s *shell) any { return s.runQuery(app.RunQuery{ID: 1, Connection: 1, Statement: "x"})() }, []string{"run x"}},
		"a look": {
			func(s *shell) any {
				return s.runQuery(app.RunQuery{ID: 1, Connection: 1, Statement: "x", Guarded: true})()
			},
			[]string{"guard on", "run x", "guard off"},
		},
		"an export": {
			func(s *shell) any {
				return s.export(app.Export{ID: 1, Connection: 1, Statement: "many", Format: export.CSVFile, Path: filepath.Join(t.TempDir(), "x.csv")})()
			},
			[]string{"guard on", "stream many", "guard off"},
		},
	} {
		fake := &fakeDB{}
		sh := &shell{
			config: Config{Logger: slog.New(slog.DiscardHandler)}, jobs: map[slot]*job{}, stopLoading: func() {},
			sessions: map[int]db.Session{1: fakeSession{fake, "a"}},
		}
		switch answer := tt.run(sh).(type) {
		case app.QueryFinished, app.ExportFinished:
		default:
			t.Errorf("%s: %+v", name, answer)
		}
		if got := fake.seen(); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
	gone := errors.New("no luck")
	if err := db.Guarded(t.Context(), struct{ db.Session }{}, func() error { return gone }); !errors.Is(err, gone) {
		t.Errorf("without a guard: %v", err)
	}
}
