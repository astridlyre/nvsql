package sqlite

import (
	"context"
	"fmt"
	"strconv"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

var (
	_ db.Streamer = (*session)(nil)
	_ db.Counter  = (*session)(nil)
)

// Stream implements db.Streamer.
func (s *session) Stream(ctx context.Context, statement string, sink db.Sink) error {
	return s.stoppable(ctx, func() error { return s.stream(statement, sink) })
}

// Count implements db.Counter.
func (s *session) Count(ctx context.Context, statement string, _ int) (int, error) {
	statement = fmt.Sprintf("select count(*) from (%s\n)", sqltext.Bare(statement, syntax))
	var count int
	err := s.Stream(ctx, statement, db.Sink{
		Columns: func([]string) error { return nil },
		Row: func(row []db.Value) (err error) {
			count, err = strconv.Atoi(row[0].Text)
			return err
		},
	})
	return count, err
}
