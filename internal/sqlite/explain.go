package sqlite

import (
	"context"
	"regexp"
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// explained are the statements that SQLite has a plan for.
var explained = []string{"select", "with", "values", "insert", "replace", "update", "delete"}

// works say what a step does. The first that fits counts.
var works = []struct {
	text *regexp.Regexp
	does []db.Work
}{
	{regexp.MustCompile(`^SCAN (CONSTANT ROW$|\(|.* VIRTUAL TABLE )`), nil},
	{regexp.MustCompile(`^SCAN .* USING (COVERING )?INDEX `), []db.Work{db.ReadsIndex}},
	{regexp.MustCompile(`^SCAN `), []db.Work{db.ReadsTable}},
	{regexp.MustCompile(`^USE TEMP B-TREE FOR .*ORDER BY`), []db.Work{db.Sorts}},
	{regexp.MustCompile(`^USE TEMP B-TREE `), []db.Work{db.Stores}},
}

func workOf(text string) []db.Work {
	for _, w := range works {
		if w.text.MatchString(text) {
			return w.does
		}
	}
	return nil
}

// Explain implements db.Explainer. SQLite tells the steps, but no estimates.
func (s *session) Explain(ctx context.Context, statement string) ([]db.Step, error) {
	result, err := s.runAfter(ctx, "explain query plan ", sqltext.Bare(statement, syntax), everything)
	if err != nil {
		return nil, err
	}
	// Each row has its number, that of the step it belongs to, and its text last.
	depths := map[string]int{}
	made := map[string]bool{} // scans of what the statement itself makes, which are no tables
	steps := make([]db.Step, len(result.Rows))
	for i, row := range result.Rows {
		depth := 0
		if parent, ok := depths[row[1].Text]; ok {
			depth = parent + 1
		}
		depths[row[0].Text] = depth
		steps[i] = db.Step{Depth: depth, Text: row[3].Text, Does: workOf(row[3].Text)}
		for _, start := range []string{"CO-ROUTINE ", "MATERIALIZE "} {
			if name, ok := strings.CutPrefix(row[3].Text, start); ok {
				made["SCAN "+name] = true
			}
		}
	}
	for i := range steps {
		if made[steps[i].Text] {
			steps[i].Does = nil
		}
	}
	return steps, nil
}
