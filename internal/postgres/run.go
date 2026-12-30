package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

var (
	_ db.Streamer = (*session)(nil)
	_ db.Counter  = (*session)(nil)
)

// Run implements db.Session.
func (s *session) Run(ctx context.Context, statement string, limit db.Limit) (db.Result, error) {
	var tag pgconn.CommandTag
	result, err := db.Collect(limit, func(sink db.Sink) error {
		var err error
		tag, err = s.run(ctx, statement, sink)
		return err
	})
	if err != nil {
		return db.Result{}, err
	}
	if result.Columns == nil && changed(tag) {
		result.Affected = tag.RowsAffected()
	}
	return result, nil
}

// changed says whether the number in a tag is that of changed rows.
func changed(tag pgconn.CommandTag) bool {
	verb, _, _ := strings.Cut(tag.String(), " ")
	return slices.Contains([]string{"INSERT", "UPDATE", "DELETE", "MERGE", "COPY"}, verb)
}

// Stream implements db.Streamer.
func (s *session) Stream(ctx context.Context, statement string, sink db.Sink) error {
	_, err := s.run(ctx, statement, sink)
	return err
}

func (s *session) run(ctx context.Context, statement string, sink db.Sink) (pgconn.CommandTag, error) {
	if copies(statement) {
		return pgconn.CommandTag{}, errors.New("COPY from stdin and to stdout needs psql; nvsql can export a result as a file")
	}
	tag, err := s.stream(ctx, statement, batchFor(statement, s.conn.TxStatus()), sink)
	return tag, mistaken(err, statement)
}

// copies says whether a statement would read from us or write to us. PostgreSQL would
// only find out halfway, and that spoils a transaction.
func copies(statement string) bool {
	return sqltext.FirstWord(statement, syntax) == "copy" && slices.ContainsFunc(sqltext.Tokens(statement, syntax), func(t sqltext.Token) bool {
		word := strings.ToLower(statement[t.Start:t.End])
		return t.Kind == sqltext.Word && (word == "stdin" || word == "stdout")
	})
}

const idle = 'I' // outside a transaction

// batchFor says how to run a statement, given the state of the transaction. Only what has
// nothing to lose may be cancelled.
func batchFor(statement string, status byte) uint32 {
	if status == idle && !sqltext.Changes(statement, syntax) && sqltext.Unfamiliar(statement, syntax) == "" {
		return allRows
	}
	return someRows
}

var errTransaction = errors.New("counting could spoil the transaction")

// Count implements db.Counter. In a transaction it refuses, because a count that fails or
// takes too long would end that.
func (s *session) Count(ctx context.Context, statement string, _ int) (int, error) {
	if s.conn.TxStatus() != idle {
		return 0, errTransaction
	}
	statement = fmt.Sprintf("select count(*) from (%s\n) as counted", sqltext.Bare(statement, syntax))
	result, err := db.Collect(db.Limit{Rows: 1, Bytes: 100}, func(sink db.Sink) error {
		_, err := s.stream(ctx, statement, allRows, sink)
		return err
	})
	if err != nil {
		return 0, err
	}
	if len(result.Rows) != 1 {
		return 0, fmt.Errorf("a count gave %d rows", len(result.Rows))
	}
	return strconv.Atoi(result.Rows[0][0].Text)
}
