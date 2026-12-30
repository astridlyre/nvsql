package postgres

import (
	"context"
	"errors"

	"flat9.dev/nvsql/internal/db"
)

var (
	_ db.Transactor = (*session)(nil)
	_ db.Guard      = (*session)(nil)
)

// What PostgreSQL says about the transaction after every answer.
const (
	idling = 'I'
	inside = 'T'
	failed = 'E'
)

var transactions = map[byte]db.Transaction{idling: db.NoTransaction, inside: db.OpenTransaction, failed: db.FailedTransaction}

// Transaction implements db.Transactor. There is no need to ask the server.
func (s *session) Transaction(context.Context) (db.Transaction, error) {
	s.busy.Lock()
	closed := s.conn.IsClosed()
	s.busy.Unlock()
	if closed {
		return db.UnknownTransaction, db.ErrSessionLost
	}
	return transactions[s.status()], nil
}

func (s *session) status() byte {
	s.busy.Lock()
	defer s.busy.Unlock()
	return s.conn.TxStatus()
}

// ours is a savepoint that nobody else is likely to have.
const ours = "nvsql_guard"

// Guard implements db.Guard. An error fails the whole transaction, so within one the work
// gets a savepoint to go back to.
func (s *session) Guard(ctx context.Context, work func() error) error {
	if s.status() != inside {
		return work()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.command("savepoint " + ours); err != nil {
		return err
	}
	err := work()
	if errors.Is(err, db.ErrSessionLost) {
		return err
	}
	if s.status() == failed {
		if problem := s.command("rollback to savepoint " + ours); problem != nil {
			return errors.Join(err, problem)
		}
	}
	return errors.Join(err, s.command("release savepoint "+ours))
}

// command runs something short to its end: stopping it halfway would do the very harm that
// a guard is there to prevent.
func (s *session) command(statement string) error {
	ctx, stop := context.WithTimeout(context.Background(), cancelTimeout)
	defer stop()
	_, err := s.stream(ctx, statement, someRows, db.Sink{
		Columns: func([]string) error { return nil }, Row: func([]db.Value) error { return nil },
	})
	return err
}
