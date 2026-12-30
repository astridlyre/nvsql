package postgres

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// complaint is an error from PostgreSQL with all that helps.
type complaint struct{ *pgconn.PgError }

func (c complaint) Error() string {
	text := c.Message
	for _, more := range []struct{ name, text string }{{"Detail", c.Detail}, {"Hint", c.Hint}, {"Where", c.Where}} {
		if more.text != "" {
			text += "\n" + more.name + ": " + more.text
		}
	}
	return text
}

func (c complaint) Unwrap() error { return c.PgError }

// mistaken adds to an error of PostgreSQL what it says about the statement.
func mistaken(err error, statement string) error {
	var refusal *pgconn.PgError
	if !errors.As(err, &refusal) || errors.Is(err, db.ErrSessionLost) {
		return err
	}
	at, found := offset(statement, int(refusal.Position))
	return &db.MistakeError{Err: complaint{refusal}, Mistake: sqltext.Mistake{Message: refusal.Message, Found: found, At: at}}
}

// offset turns a position into bytes. PostgreSQL counts characters, from 1.
func offset(statement string, position int) (at int, found bool) {
	if position < 1 {
		return 0, false
	}
	for at = range statement {
		if position--; position == 0 {
			return at, true
		}
	}
	return len(statement), position == 1
}
