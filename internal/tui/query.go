package tui

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// slot is a kind of work that may take long. There is one job of each at most.
type slot string

const (
	queries  slot = "query"
	plans    slot = "plan"
	exports  slot = "export"
	counting slot = "count" // gives way to all others
	traces   slot = "trace"
	checking slot = "check" // whether a connection works; over in a moment
)

// job is work that is going on.
type job struct {
	id         int
	connection int // whose session it uses, or 0
	cancel     context.CancelFunc
	done       chan struct{} // closed once the session is free again
}

// begin notes that work starts. Whatever else uses the session has to end first,
// and wait returns when it has: a count is told to stop, and a check is quick. Call end when the work is over.
func (s *shell) begin(kind slot, id, connection int) (ctx context.Context, wait, end func()) {
	stopped := s.stop(func(k slot, j *job) bool { return k == counting && j.connection == connection })
	check := s.jobs[checking]
	wait = func() {
		stopped()
		if check != nil && check.connection == connection {
			<-check.done
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{id: id, connection: connection, cancel: cancel, done: make(chan struct{})}
	s.jobs[kind] = j
	return ctx, wait, func() {
		cancel()
		close(j.done)
	}
}

// cancel tells a job to stop, if it is still the current one.
func (s *shell) cancel(kind slot, id int) {
	if j := s.jobs[kind]; j != nil && j.id == id {
		j.cancel()
	}
}

// stop tells jobs to stop. The returned function waits until they have.
func (s *shell) stop(which func(slot, *job) bool) (wait func()) {
	var stopped []*job
	for k, j := range s.jobs {
		if which(k, j) {
			j.cancel()
			stopped = append(stopped, j)
		}
	}
	return func() {
		for _, j := range stopped {
			<-j.done
		}
	}
}

// uses says whether something is going on in a session.
func (s *shell) uses(connection int) bool {
	for _, j := range s.jobs {
		if j.connection != connection {
			continue
		}
		select {
		case <-j.done:
		default:
			return true
		}
	}
	return false
}

// stopSession stops all that uses a connection.
func (s *shell) stopSession(connection int) (wait func()) {
	return s.stop(func(_ slot, j *job) bool { return j.connection == connection })
}

func (s *shell) runQuery(effect app.RunQuery) tea.Cmd {
	session, ok := s.sessions[effect.Connection]
	if !ok {
		return func() tea.Msg {
			return app.QueryFailed{ID: effect.ID, Problem: "the connection is closed", ConnectionLost: true}
		}
	}
	ctx, wait, end := s.begin(queries, effect.ID, effect.Connection)
	return func() tea.Msg {
		defer end()
		wait()
		begin := time.Now()
		var result db.Result
		work := func() (err error) {
			result, err = session.Run(ctx, effect.Statement, effect.Limit)
			return err
		}
		var err error
		if effect.Guarded {
			err = db.Guarded(ctx, session, work)
		} else {
			err = work()
		}
		took := time.Since(begin)
		// Never log the error itself: it often quotes the statement.
		transaction := db.UnknownTransaction
		if !errors.Is(err, db.ErrSessionLost) {
			ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
			transaction = transactionIn(ctx, session)
			cancel()
		}
		s.config.Logger.Info("query ended", "took", took, "rows", len(result.Rows), "failed", err != nil)
		if err != nil {
			return app.QueryFailed{
				ID: effect.ID, Problem: err.Error(), Mistake: mistakeIn(err), Took: took,
				Cancelled: errors.Is(err, context.Canceled), ConnectionLost: errors.Is(err, db.ErrSessionLost), Transaction: transaction,
				Undone: errors.Is(err, db.ErrTransactionUndone),
			}
		}
		return app.QueryFinished{ID: effect.ID, Result: result, Took: took, Transaction: transaction}
	}
}

func (s *shell) explain(effect app.Explain) tea.Cmd {
	var plan func(context.Context, string) ([]db.Step, error)
	if explainer, ok := s.sessions[effect.Connection].(db.Explainer); ok && !effect.Measure {
		plan = explainer.Explain
	}
	if measurer, ok := s.sessions[effect.Connection].(db.Measurer); ok && effect.Measure {
		plan = measurer.Measure
	}
	if plan == nil {
		return func() tea.Msg {
			return app.ExplainFailed{ID: effect.ID, Problem: "nvsql can't explain statements here"}
		}
	}
	ctx, wait, end := s.begin(plans, effect.ID, effect.Connection)
	return func() tea.Msg {
		defer end()
		wait()
		begin := time.Now()
		steps, err := plan(ctx, effect.Statement)
		took := time.Since(begin)
		s.config.Logger.Info("plan ended", "took", took, "steps", len(steps), "failed", err != nil)
		if err != nil { // not logged, as it may quote the statement
			return app.ExplainFailed{
				ID: effect.ID, Problem: err.Error(), Mistake: mistakeIn(err),
				Cancelled: errors.Is(err, context.Canceled), ConnectionLost: errors.Is(err, db.ErrSessionLost),
			}
		}
		return app.Explained{ID: effect.ID, Steps: steps, Took: took}
	}
}

func (s *shell) trace(effect app.Trace) tea.Cmd {
	tracer, ok := s.sessions[effect.Connection].(db.Tracer)
	if !ok {
		return func() tea.Msg {
			return app.TraceFailed{ID: effect.ID, Problem: "this database doesn't say"}
		}
	}
	ctx, wait, end := s.begin(traces, effect.ID, effect.Connection)
	return func() tea.Msg {
		defer end()
		wait()
		begin := time.Now()
		origins, err := tracer.Trace(ctx, effect.Statement, effect.Columns)
		s.config.Logger.Info("trace ended", "took", time.Since(begin), "failed", err != nil)
		if err != nil { // not logged, as it may quote the statement
			return app.TraceFailed{
				ID: effect.ID, Problem: err.Error(),
				Cancelled: errors.Is(err, context.Canceled), ConnectionLost: errors.Is(err, db.ErrSessionLost),
			}
		}
		return app.Traced{ID: effect.ID, Origins: origins}
	}
}

func mistakeIn(err error) sqltext.Mistake {
	var problem *db.MistakeError
	if errors.As(err, &problem) {
		return problem.Mistake
	}
	return sqltext.Mistake{}
}

// countRows says nothing if it can't tell: the user didn't ask.
func (s *shell) countRows(effect app.CountRows) tea.Cmd {
	counter, ok := s.sessions[effect.Connection].(db.Counter)
	if !ok {
		return nil
	}
	ctx, wait, end := s.begin(counting, effect.Run, effect.Connection)
	return func() tea.Msg {
		defer end()
		wait()
		ctx, cancel := context.WithTimeout(ctx, effect.Within)
		defer cancel()
		begin := time.Now()
		rows, err := counter.Count(ctx, effect.Statement, effect.Columns)
		s.config.Logger.Info("count ended", "took", time.Since(begin), "rows", rows, "failed", err != nil)
		if err != nil {
			return nil
		}
		return app.RowsCounted{Run: effect.Run, Rows: rows}
	}
}
