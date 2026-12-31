package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// names is a second connection, on which we look things up while the user's own runs a
// query. It opens when it is first needed.
type names struct {
	settings *pgconn.Config
	turn     chan struct{} // holds one value while the connection is in use
	conn     *pgconn.PgConn
	life     context.Context // ends when the session closes
	end      context.CancelFunc
}

func newNames(settings *pgconn.Config) *names {
	settings = settings.Copy()
	settings.RuntimeParams["application_name"] = "nvsql names"
	life, end := context.WithCancel(context.Background())
	return &names{settings: settings, turn: make(chan struct{}, 1), life: life, end: end}
}

// setUp comes first in every batch, and lasts until its end. A pooler such as PgBouncer
// would refuse these as settings of the connection, or give that to others with them.
//
//   - Without a search path everything is written with its schema, except what PostgreSQL
//     brings.
//   - The user's own transaction may hold a lock, and it won't end while we wait.
const setUp = `select set_config('search_path', '', true), set_config('transaction_read_only', 'on', true), set_config('lock_timeout', '2s', true)`

var errClosed = errors.New("the connection is closed")

// query is a question for the catalog.
type query struct {
	text    string
	columns int // of each row; whoever reads the rows relies on it
	with    []string
}

// errGarbled is what a server says that isn't one, or that something on the way has changed.
var errGarbled = errors.New("the server sent something that doesn't fit the question")

// ask sends all questions at once, and returns the rows of each. A null comes as an empty
// text.
func (n *names) ask(ctx context.Context, queries ...query) ([][][]string, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	defer context.AfterFunc(n.life, stop)()
	select {
	case n.turn <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-n.turn }()
	if n.life.Err() != nil {
		return nil, errClosed
	}
	for {
		fresh := n.conn == nil || n.conn.IsClosed()
		if fresh {
			conn, err := pgconn.ConnectConfig(ctx, n.settings)
			if err != nil {
				return nil, refused(err)
			}
			n.conn = conn
		}
		rows, err := send(ctx, n.conn, queries)
		// It may have died while nobody looked. These only read, so they may run again.
		if err == nil || fresh || ctx.Err() != nil || !n.conn.IsClosed() {
			return rows, err
		}
	}
}

func send(ctx context.Context, conn *pgconn.PgConn, queries []query) ([][][]string, error) {
	batch := &pgconn.Batch{}
	batch.ExecParams(setUp, nil, nil, nil, nil)
	for _, q := range queries {
		values := make([][]byte, len(q.with))
		for i, value := range q.with {
			values[i] = []byte(value)
		}
		batch.ExecParams(q.text, values, nil, nil, nil)
	}
	results, err := conn.ExecBatch(ctx, batch).ReadAll()
	if err != nil {
		if refusal := (*pgconn.PgError)(nil); errors.As(err, &refusal) {
			return nil, complaint{refusal}
		}
		return nil, err
	}
	if len(results) != 1+len(queries) {
		return nil, fmt.Errorf("%d answers to %d questions", len(results)-1, len(queries))
	}
	answers := make([][][]string, len(queries))
	for i, result := range results[1:] {
		if result.Err != nil {
			return nil, result.Err
		}
		for _, values := range result.Rows {
			if len(values) != queries[i].columns {
				return nil, errGarbled
			}
			row := make([]string, len(values))
			for j, value := range values {
				row[j] = string(value)
			}
			answers[i] = append(answers[i], row)
		}
	}
	return answers, nil
}

func (n *names) close() {
	n.end()
	n.turn <- struct{}{} // once whatever runs has stopped
	defer func() { <-n.turn }()
	if n.conn != nil && !n.conn.IsClosed() {
		ctx, stop := context.WithTimeout(context.Background(), cancelTimeout)
		defer stop()
		_ = n.conn.Close(ctx) // it only read
	}
}
