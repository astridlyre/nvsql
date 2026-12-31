// Package postgres is the database adapter for PostgreSQL 15 and later.
package postgres

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"

	"flat9.dev/nvsql/internal/db"
)

// cancelTimeout is how long a cancel request gets, and how long the statement gets to
// stop, before we give up on the connection.
const cancelTimeout = 5 * time.Second

// cancelPause is how long we wait before we ask again. It doubles each time.
const cancelPause = 50 * time.Millisecond

// session speaks the protocol of PostgreSQL itself, because the driver can't stop in the
// middle of a result without harm.
type session struct {
	conn  *pgconn.PgConn
	busy  sync.Mutex // held for as long as conn is in use
	names *names

	unverified bool

	pathLock sync.Mutex
	path     string // the search path, as it was when we last asked
}

// There are two ways to stop once the sink has had enough:
//
//   - Asking for so many rows at a time, and then for no more. That is no error, so what the
//     statement did stays, and so does the transaction. But PostgreSQL uses only one core.
//   - Asking for allRows, and cancelling. That is quicker, but an error: it spoils an open
//     transaction, and undoes a statement such as INSERT … RETURNING.
const (
	allRows  uint32 = 0
	someRows uint32 = 1024
)

// stream runs a statement and hands over its rows.
func (s *session) stream(ctx context.Context, statement string, batch uint32, sink db.Sink) (pgconn.CommandTag, error) {
	s.busy.Lock()
	defer s.busy.Unlock()
	return s.exchange(ctx, statement, batch, sink)
}

// exchange is stream for whoever holds the connection.
func (s *session) exchange(ctx context.Context, statement string, batch uint32, sink db.Sink) (pgconn.CommandTag, error) {
	if err := ctx.Err(); err != nil {
		return pgconn.CommandTag{}, err
	}
	release := s.cancelWith(ctx)
	defer release()

	server := s.conn.Frontend()
	server.SendParse(&pgproto3.Parse{Query: statement})
	server.SendBind(&pgproto3.Bind{})
	server.SendDescribe(&pgproto3.Describe{ObjectType: 'P'})
	server.SendExecute(&pgproto3.Execute{MaxRows: batch})
	server.Send(&pgproto3.Flush{})
	if err := server.Flush(); err != nil {
		return pgconn.CommandTag{}, lost(err)
	}

	var tag pgconn.CommandTag
	var fields []uint32 // the types of the columns
	var problem error   // the first one, whether the server's or the sink's
	synced := false     // we have said that this was all, so what comes now is about the end
	for {
		// The context would close the connection, so it isn't given.
		message, err := s.conn.ReceiveMessage(context.Background())
		if err != nil {
			return tag, lost(err)
		}
		enough, over := problem != nil, false
		switch message := message.(type) {
		case *pgproto3.RowDescription:
			names := make([]string, len(message.Fields))
			fields = make([]uint32, len(message.Fields))
			for i, field := range message.Fields {
				names[i], fields[i] = string(field.Name), field.DataTypeOID
			}
			problem = sink.Columns(names)
		case *pgproto3.DataRow:
			if problem == nil {
				problem = ctx.Err()
			}
			if problem == nil {
				var row []db.Value
				if row, problem = readRow(message.Values, fields); problem == nil {
					problem = sink.Row(row)
				}
			}
		case *pgproto3.PortalSuspended:
			if over = problem != nil; !over {
				server.SendExecute(&pgproto3.Execute{MaxRows: batch})
				server.Send(&pgproto3.Flush{})
				if err := server.Flush(); err != nil {
					return tag, lost(err)
				}
			}
		case *pgproto3.CopyInResponse: // we have nothing to send
			server.Send(&pgproto3.CopyFail{Message: "nvsql has no input to send"})
			if err := server.Flush(); err != nil {
				return tag, lost(err)
			}
		case *pgproto3.CommandComplete:
			tag, over = pgconn.NewCommandTag(string(message.CommandTag)), true
		case *pgproto3.EmptyQueryResponse:
			problem, over = errors.New("no statement"), true
		case *pgproto3.ErrorResponse:
			// At the end, a commit has failed. Then nothing of the statement stays, and that
			// matters more than why we stopped reading.
			if problem == nil || synced {
				problem = pgconn.ErrorResponseToPgError(message)
			}
			over = true
		case *pgproto3.ReadyForQuery:
			if ctx.Err() != nil && problem != nil {
				problem = ctx.Err()
			}
			return tag, problem
		}
		if batch == allRows && problem != nil && !enough && !over {
			s.cancel() // and skip what is still on its way
		}
		if over && !synced { // the server waits for this before it is ready again, and answers each one
			synced = true
			server.SendSync(&pgproto3.Sync{})
			if err := server.Flush(); err != nil {
				return tag, lost(err)
			}
		}
	}
}

// cancelWith asks the server to stop the statement when ctx ends, until release is
// called. After that no request is under way any more.
func (s *session) cancelWith(ctx context.Context) (release func()) {
	finished, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-finished:
			return
		case <-ctx.Done():
		}
		if !s.insist(finished) {
			_ = s.conn.Conn().SetDeadline(time.Now()) // it doesn't answer any more
		}
	}()
	return func() {
		close(finished)
		<-done
	}
}

// insist asks the server to stop the statement until it has. Once is not enough: the
// server ignores a request that overtakes the statement.
func (s *session) insist(finished <-chan struct{}) (stopped bool) {
	if !s.cancel() {
		return false
	}
	patience := time.After(cancelTimeout)
	for pause := cancelPause; ; pause *= 2 {
		select {
		case <-finished:
			return true
		case <-patience:
			return false
		case <-time.After(pause):
			s.cancel()
		}
	}
}

// cancel asks the server to stop the statement. Once it returns, the request can't hit a
// later one.
func (s *session) cancel() (asked bool) {
	ctx, stop := context.WithTimeout(context.Background(), cancelTimeout)
	defer stop()
	return s.conn.CancelRequest(ctx) == nil
}

func lost(err error) error { return errors.Join(fmt.Errorf("connection: %w", err), db.ErrSessionLost) }

// numbers are the types whose text is a number: int8, int2, int4, oid, float4, float8
// and numeric.
var numbers = map[uint32]bool{20: true, 21: true, 23: true, 26: true, 700: true, 701: true, 1700: true}

const (
	boolean uint32 = 16
	bytea   uint32 = 17
)

func readRow(values [][]byte, types []uint32) ([]db.Value, error) {
	if len(values) != len(types) {
		return nil, fmt.Errorf("the server sent a row of %d values for %d columns", len(values), len(types))
	}
	row := make([]db.Value, len(values))
	for i, value := range values {
		if value != nil {
			row[i] = readValue(string(value), types[i])
		}
	}
	return row, nil
}

func readValue(text string, kind uint32) db.Value {
	switch {
	case numbers[kind]:
		return db.Value{Kind: db.Number, Text: text}
	case kind == bytea:
		return db.Value{Kind: db.Binary, Text: readBytes(text)}
	case kind == boolean:
		return db.Value{Kind: db.Text, Text: strconv.FormatBool(text == "t")}
	}
	return db.Value{Kind: db.Text, Text: text}
}

// readBytes reads both ways PostgreSQL writes them: in hexadecimal, or as they are, with
// a backslash before another one and before three octal digits.
func readBytes(text string) string {
	if digits, ok := strings.CutPrefix(text, `\x`); ok {
		if decoded, err := hex.DecodeString(digits); err == nil {
			return string(decoded)
		}
		return text
	}
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] == '\\' && i+1 < len(text) {
			if i+3 < len(text) && text[i+1] != '\\' {
				octal, _ := strconv.ParseUint(text[i+1:i+4], 8, 8)
				b.WriteByte(byte(octal))
				i += 3
				continue
			}
			i++
		}
		b.WriteByte(text[i])
	}
	return b.String()
}
