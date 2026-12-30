package sqlite

import (
	"context"

	"flat9.dev/nvsql/internal/db"
)

// Transaction implements db.Transactor.
func (s *session) Transaction(ctx context.Context) (db.Transaction, error) {
	state := db.NoTransaction
	err := s.stoppable(ctx, func() error {
		if !s.conn.AutocommitEnabled() {
			state = db.OpenTransaction
		}
		return nil
	})
	return state, err
}
