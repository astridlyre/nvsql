package dbtest

import (
	"context"
	"errors"
	"math/rand/v2"
	"strconv"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
)

// transactor returns a session that can tell about its transaction, and a way to
// check what it tells.
func (s Subject) transactor(t *testing.T) (session tester, tells func(after string) db.Transaction) {
	session = s.session(t)
	transactor, ok := session.db.(db.Transactor)
	if !ok {
		t.Skip("can't tell")
	}
	return session, func(after string) db.Transaction {
		t.Helper()
		state, err := transactor.Transaction(timeout(t))
		if err != nil || state == db.UnknownTransaction {
			t.Fatalf("after %s: %q, %v", after, state, err)
		}
		// Whatever it says about a failure has to be true.
		if _, err := session.db.Run(timeout(t), "select 1", plenty); (err != nil) != (state == db.FailedTransaction) {
			t.Errorf("after %s: the transaction is %s, and the next statement gives %v", after, state, err)
		}
		return state
	}
}

// knowsTransactions applies to adapters that can tell about their transaction.
func (s Subject) knowsTransactions(t *testing.T) {
	session, tells := s.transactor(t)
	expect := func(after string, want ...db.Transaction) (got db.Transaction) {
		t.Helper()
		for _, w := range want {
			if got = tells(after); got == w {
				return got
			}
		}
		t.Errorf("after %s: %s, want %q", after, got, want)
		return got
	}
	expect("connecting", db.NoTransaction)
	session.numbers()
	expect("a change of its own", db.NoTransaction)
	for _, mistake := range []bool{false, true} {
		for _, end := range []string{"commit", "rollback"} {
			session.must("begin", plenty)
			expect("begin", db.OpenTransaction)
			session.must("insert into numbers values (4)", plenty)
			session.must("delete from numbers where n = 4", plenty)
			expect("a change", db.OpenTransaction)
			state := db.OpenTransaction
			if mistake {
				if _, err := session.db.Run(timeout(t), "select * from nvsql_no_such_table", plenty); err == nil {
					t.Error("a mistake went through")
				}
				state = expect("a mistake", db.OpenTransaction, db.FailedTransaction)
			}
			// Nobody may believe that something is committed when it isn't.
			_, err := session.db.Run(timeout(t), end, plenty)
			if (err != nil) != (state == db.FailedTransaction && end == "commit") || errors.Is(err, db.ErrSessionLost) {
				t.Errorf("%s when it is %s: %v", end, state, err)
			}
			expect(end, db.NoTransaction)
		}
	}

	session.must("begin", plenty)
	session.must(s.Endless, db.Limit{Rows: 5, Bytes: 1 << 20})
	expect("rows left unread", db.OpenTransaction)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := session.db.Run(ctx, s.Slow, plenty); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("stopped: %v", err)
	}
	expect("a cancelled query", db.OpenTransaction, db.FailedTransaction)
	session.must("rollback", plenty)
	expect("rollback", db.NoTransaction)
	session.alive()
}

// sparesTransactions checks that what nvsql does by itself never costs the user
// their transaction, whatever goes wrong with it, and whenever it is stopped.
func (s Subject) sparesTransactions(t *testing.T) {
	session, tells := s.transactor(t)
	session.numbers()
	look := func(statement string, limit db.Limit) func(context.Context) error {
		return func(ctx context.Context) error {
			return db.Guarded(ctx, session.db, func() error {
				_, err := session.db.Run(ctx, statement, limit)
				return err
			})
		}
	}
	ours := map[string]func(context.Context) error{
		"a look": look("select * from numbers", plenty), "a look at the first rows": look(s.Endless, db.Limit{Rows: 3, Bytes: 1000}),
		"a look at nothing": look("select * from nvsql_no_such_table", plenty), "a slow look": look(s.Slow, plenty),
	}
	for name, statement := range map[string]string{"": "select n from numbers", " a mistake": "select * from nvsql_no_such_table", " without end": s.Endless} {
		if streamer, ok := session.db.(db.Streamer); ok {
			ours["exporting"+name] = func(ctx context.Context) error {
				full, rows := errors.New("the disk is full"), 0
				return db.Guarded(ctx, session.db, func() error {
					return streamer.Stream(ctx, statement, db.Sink{Columns: func([]string) error { return nil }, Row: func([]db.Value) error {
						if rows++; rows == 3000 {
							return full
						}
						return nil
					}})
				})
			}
		}
		if counter, ok := session.db.(db.Counter); ok {
			ours["counting"+name] = func(ctx context.Context) error { _, err := counter.Count(ctx, statement, 1); return err }
		}
		if explainer, ok := session.db.(db.Explainer); ok {
			ours["explaining"+name] = func(ctx context.Context) error { _, err := explainer.Explain(ctx, statement); return err }
		}
		if measurer, ok := session.db.(db.Measurer); ok {
			ours["measuring"+name] = func(ctx context.Context) error { _, err := measurer.Measure(ctx, statement); return err }
		}
		if tracer, ok := session.db.(db.Tracer); ok {
			ours["tracing"+name] = func(ctx context.Context) error { _, err := tracer.Trace(ctx, statement, 1); return err }
		}
	}
	begin := func(patience time.Duration, work func(context.Context) error) error {
		ctx, cancel := context.WithTimeout(t.Context(), patience)
		defer cancel()
		return work(ctx)
	}
	random := rand.New(rand.NewPCG(3, 4)) //nolint:gosec // only picks a moment
	for round, end := 0, time.Now().Add(3*time.Second); round < 3 || time.Now().Before(end); round++ {
		session.must("begin", plenty)
		rows, failed := 3, 0
		for name, work := range ours { // in any order
			session.must("insert into numbers values (9)", plenty)
			rows++
			patience := time.Duration(random.IntN(30_000)) * time.Microsecond
			err := begin(patience, work)
			if err != nil {
				failed++
			}
			if errors.Is(err, db.ErrSessionLost) {
				t.Fatalf("%s: %v", name, err)
			}
			if got := tells(name); got != db.OpenTransaction {
				t.Fatalf("%s, with %v, left the transaction %s: %v", name, patience, got, err)
			}
			if got := session.must("select count(*) from numbers", plenty).Rows[0][0].Text; got != strconv.Itoa(rows) {
				t.Fatalf("after %s there are %s rows, not %d", name, got, rows)
			}
		}
		if failed == 0 {
			t.Error("nothing went wrong, so this proves nothing")
		}
		session.must("rollback", plenty)
		session.alive()
	}

	// Without a transaction it starts none, and in one that has failed it stays so.
	for name, work := range ours {
		_ = begin(20*time.Millisecond, work)
		if got := tells(name); got != db.NoTransaction {
			t.Fatalf("%s: the transaction is %s", name, got)
		}
	}
	session.must("begin", plenty)
	_, _ = session.db.Run(timeout(t), "select * from nvsql_no_such_table", plenty)
	before := tells("a mistake")
	for name, work := range ours {
		_ = begin(20*time.Millisecond, work)
		if got := tells(name); got != before {
			t.Fatalf("%s: the transaction was %s, and is %s", name, before, got)
		}
	}
	session.must("rollback", plenty)
	session.alive()
}
