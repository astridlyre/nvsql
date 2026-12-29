package sqlite

import (
	"context"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// explained are the statements that SQLite has a plan for.
var explained = []string{"select", "with", "values", "insert", "replace", "update", "delete"}

// Explain implements db.Explainer. SQLite tells the steps, but no estimates.
func (s *session) Explain(ctx context.Context, statement string) ([]db.Step, error) {
	result, err := s.Run(ctx, "explain query plan "+sqltext.Bare(statement, syntax), everything)
	if err != nil {
		return nil, err
	}
	// Each row has its number, that of the step it belongs to, and its text last.
	depths := map[string]int{}
	steps := make([]db.Step, len(result.Rows))
	for i, row := range result.Rows {
		depth := 0
		if parent, ok := depths[row[1].Text]; ok {
			depth = parent + 1
		}
		depths[row[0].Text] = depth
		steps[i] = db.Step{Depth: depth, Text: row[3].Text}
	}
	return steps, nil
}
