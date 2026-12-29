package sqlite

import "context"

// InTransaction implements db.Transactor.
func (s *session) InTransaction(ctx context.Context) (bool, error) {
	open := false
	err := s.stoppable(ctx, func() error {
		open = !s.conn.AutocommitEnabled()
		return nil
	})
	return open, err
}
