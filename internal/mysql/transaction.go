package mysql

import (
	"context"
	"errors"
	"reflect"

	"flat9.dev/nvsql/internal/db"
)

// inTransaction is the bit of the server's status that says so. The server
// sends its status with every answer.
const inTransaction = 1

// Transaction implements db.Transactor. SQL has no way to ask that needs no
// privileges, and the driver keeps the status to itself, so we read its field.
// The contract tests notice if that ever moves.
func (s *session) Transaction(ctx context.Context) (db.Transaction, error) {
	s.busy.Lock()
	defer s.busy.Unlock()
	// Errors come without a status, though one may have ended a transaction. An
	// answer to a ping has it, and leaves the warnings of the last statement.
	if err := s.conn.PingContext(ctx); err != nil {
		return db.UnknownTransaction, err
	}
	state := db.NoTransaction
	err := s.conn.Raw(func(conn any) error {
		value := reflect.Indirect(reflect.ValueOf(conn))
		if value.Kind() != reflect.Struct {
			return errors.New("the driver's connection is not what it was")
		}
		status := value.FieldByName("status")
		if !status.IsValid() || !status.CanUint() {
			return errors.New("the driver has no status any more")
		}
		if status.Uint()&inTransaction != 0 {
			state = db.OpenTransaction
		}
		return nil
	})
	return state, err
}
