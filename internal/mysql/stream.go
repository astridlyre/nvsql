package mysql

import (
	"context"
	"fmt"
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

var (
	_ db.Streamer = (*session)(nil)
	_ db.Counter  = (*session)(nil)
)

// Stream implements db.Streamer.
func (s *session) Stream(ctx context.Context, statement string, sink db.Sink) error {
	err := s.stoppable(ctx, func(hard context.Context) error { return s.stream(hard, ctx, statement, sink) })
	if err == nil {
		err = ctx.Err() // some statements end early without an error
	}
	return err
}

// Count implements db.Counter.
func (s *session) Count(ctx context.Context, statement string, columns int) (int, error) {
	// A table can't have two columns of one name, so they all get new ones.
	names := make([]string, columns)
	for i := range names {
		names[i] = fmt.Sprintf("c%d", i)
	}
	statement = fmt.Sprintf("select count(*) from (%s\n) as counted (%s)", sqltext.Bare(statement, syntax), strings.Join(names, ","))
	var count int
	err := s.stoppable(ctx, func(hard context.Context) error { return s.conn.QueryRowContext(hard, statement).Scan(&count) })
	if err == nil {
		err = ctx.Err()
	}
	return count, err
}
