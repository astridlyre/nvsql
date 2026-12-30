package postgres

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/sqltext"
)

// just demo runs the same queries on each database, and nobody notices when one of them
// no longer works.
func TestDemo(t *testing.T) {
	const folder = "../../scripts/demo/"
	read := func(path string) string {
		t.Helper()
		text, err := os.ReadFile(path) //nolint:gosec // our own files
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	s, _ := inSchema(t)
	s.all(t, read(folder+"bookshop-postgres.sql"))
	saved, err := filepath.Glob(folder + "saved/bookshop/*.sql")
	if err != nil || len(saved) == 0 {
		t.Fatalf("no saved queries: %v", err)
	}
	queries := read(folder + "queries.sql")
	for _, path := range saved {
		queries += ";\n" + read(path)
	}
	for _, piece := range sqltext.Pieces(queries, syntax) {
		if sqltext.FirstWord(piece.Text, syntax) == "" {
			continue
		}
		result, err := s.Run(t.Context(), piece.Text, some)
		if strings.Contains(piece.Text, "titel") {
			if err == nil {
				t.Error("the mistake is none")
			}
		} else if err != nil || len(result.Rows) == 0 {
			t.Errorf("%s\n%v, %d rows", piece.Text, err, len(result.Rows))
		}
	}
}
