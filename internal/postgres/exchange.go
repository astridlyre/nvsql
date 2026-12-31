package postgres

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"

	"flat9.dev/nvsql/internal/db"
)

// exchange is how far the answer to one statement has got. It is a value, and its
// functions are pure: they take what happened and say what to do about it. stream.go does
// it.
type exchange struct {
	batch   uint32 // how many rows to ask for at a time
	phase   phase
	types   []uint32 // of the columns
	tag     pgconn.CommandTag
	problem error // the first one, whether the server's or the sink's
}

type phase int

const (
	receiving phase = iota // the rows are wanted
	skipping               // they aren't any more, but the statement hasn't ended
	ending                 // we have said that this was all, so what comes now is about the end
	over                   // the server is ready for the next statement
)

// todo is what to do next. Columns and a row go to the sink; if it refuses them, that
// goes to stop.
type todo struct {
	columns []string   // nil without any
	row     []db.Value // nil without any
	send    []pgproto3.FrontendMessage
	cancel  bool // ask the server to stop the statement
}

// ask starts an exchange.
func ask(statement string, batch uint32) (exchange, todo) {
	return exchange{batch: batch}, todo{send: []pgproto3.FrontendMessage{
		&pgproto3.Parse{Query: statement}, &pgproto3.Bind{}, &pgproto3.Describe{ObjectType: 'P'},
		&pgproto3.Execute{MaxRows: batch}, &pgproto3.Flush{},
	}}
}

// next takes a message from the server. The server may use its memory again after that.
func (e exchange) next(message pgproto3.BackendMessage) (exchange, todo) {
	switch message := message.(type) {
	case *pgproto3.RowDescription:
		if e.phase != receiving {
			break
		}
		names := make([]string, len(message.Fields))
		e.types = make([]uint32, len(message.Fields))
		for i, field := range message.Fields {
			names[i], e.types[i] = string(field.Name), field.DataTypeOID
		}
		return e, todo{columns: names}
	case *pgproto3.DataRow:
		if e.phase != receiving {
			break
		}
		row, err := readRow(message.Values, e.types)
		if err != nil {
			return e.stop(err)
		}
		return e, todo{row: row}
	case *pgproto3.PortalSuspended:
		if e.phase == receiving {
			return e, todo{send: []pgproto3.FrontendMessage{&pgproto3.Execute{MaxRows: e.batch}, &pgproto3.Flush{}}}
		}
		return e.end()
	case *pgproto3.CopyInResponse: // we have nothing to send
		return e, todo{send: []pgproto3.FrontendMessage{&pgproto3.CopyFail{Message: "nvsql has no input to send"}}}
	case *pgproto3.CommandComplete:
		e.tag = pgconn.NewCommandTag(string(message.CommandTag))
		return e.end()
	case *pgproto3.EmptyQueryResponse:
		if e.problem == nil {
			e.problem = errors.New("no statement")
		}
		return e.end()
	case *pgproto3.ErrorResponse:
		// At the end, a commit has failed. Then nothing of the statement stays, and that
		// matters more than why we stopped reading.
		if e.problem == nil || e.phase == ending {
			e.problem = pgconn.ErrorResponseToPgError(message)
		}
		return e.end()
	case *pgproto3.ReadyForQuery:
		e.phase = over
	}
	return e, todo{}
}

// stop ends the reading because of a problem on our side. If the server was asked for all
// rows, only a cancel keeps it from sending them.
func (e exchange) stop(problem error) (exchange, todo) {
	if e.phase != receiving {
		return e, todo{}
	}
	e.phase, e.problem = skipping, problem
	return e, todo{cancel: e.batch == allRows}
}

// end says that this was all. The server waits for that before it is ready again, and
// answers each one: a second one would shift all later answers.
func (e exchange) end() (exchange, todo) {
	if e.phase == ending {
		return e, todo{}
	}
	e.phase = ending
	return e, todo{send: []pgproto3.FrontendMessage{&pgproto3.Sync{}}}
}
