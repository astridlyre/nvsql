package postgres

import (
	"context"
	"fmt"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
)

// Looking up names must not be felt in the user's session, whatever that is doing.
func TestNamesLeaveTheSessionAlone(t *testing.T) {
	s, name := inSchema(t)
	s.must(t, "begin")
	s.listed(t)
	s.must(t, "set transaction isolation level serializable") // only possible before the first query
	s.must(t, "create table fresh (a int)")
	if _, err := s.Run(t.Context(), "select 1 / 0", some); err == nil {
		t.Fatal("no error")
	}
	if got := s.listed(t).Current; got != name { // it can't be asked now
		t.Errorf("in a failed transaction: %q", got)
	}
	if got, _ := s.Transaction(t.Context()); got != db.FailedTransaction {
		t.Errorf("the transaction is %q", got)
	}
	s.must(t, "rollback")

	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond) // often too short
				_, _ = s.Schema(ctx)
				cancel()
			}
		}
	}()
	s.must(t, "begin")
	for i := range 200 {
		if got := s.must(t, fmt.Sprint("select ", i)).Rows[0][0].Text; got != fmt.Sprint(i) {
			t.Errorf("got %s, want %d", got, i)
			break
		}
		if got, err := s.Transaction(t.Context()); got != db.OpenTransaction || err != nil {
			t.Errorf("the transaction is %q, %v", got, err)
			break
		}
	}
	close(stop)
	<-done
	s.must(t, "commit")
}

// A table that the user is changing in a transaction is locked. That must not take forever.
func TestDefinitionsDontWaitForLocks(t *testing.T) {
	s, name := inSchema(t)
	s.all(t, "create table a (x int); create view v as select x from a; begin; alter table a add y int; create or replace view v as select 1 as x")
	begin := time.Now()
	_, _ = s.Definition(t.Context(), db.Object{Namespace: name, Kind: db.View, Name: "v"})
	if _, err := s.Definition(t.Context(), db.Object{Namespace: name, Kind: db.BaseTable, Name: "a"}); err != nil {
		t.Error(err)
	}
	if took := time.Since(begin); took > 4*time.Second {
		t.Errorf("took %v", took)
	}
	s.must(t, "rollback")
}

func TestOnce(t *testing.T) {
	for statement, want := range map[string]bool{
		"select a, b from t":                                  true,
		"table t":                                             true,
		"select t.a, t.b, t.a from s.t":                       true,
		"select * from t, u":                                  true,
		"select * from t, T":                                  false,
		`select * from t join s."t" x on true`:                false,
		"select * from t /* , t */ where a in (select 1)":     true,
		"select * from t where a in (select a from t)":        false,
		"select * from (t cross join u) cross join t x":       false,
		"select * from (select * from t) a, lateral only t b": false,
		"with x as (table t) select * from x a, x b":          false,
		"with x as (table t) select * from x":                 true,
		"update t set a = 1 from t u returning t.a, u.b":      false,
		"delete from t using t u returning *":                 false,
		`select * from t join U&"\0074" u on true`:            false,
		"select * from s.t, t":                                false, `select * from "a,b".t, "t"`: false, "select * from s.a, s.b": true,
		"select * from s . t, t":                     false,
		"select count(a, b), a from t order by a, a": true,
	} {
		if got := once(statement); got != want {
			t.Errorf("%s: %v", statement, got)
		}
	}
}
