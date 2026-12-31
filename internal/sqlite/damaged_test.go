package sqlite

import (
	"context"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/testkit"
)

// Disks fail, and copies end halfway. Whatever is in a file, we show what can be read or
// say that it is broken.
func TestDamagedFiles(t *testing.T) {
	folder := t.TempDir()
	whole := filepath.Join(folder, "whole.db")
	build := func() {
		if err := os.WriteFile(whole, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Adapter{}.Open(t.Context(), file(whole))
		if err != nil {
			t.Fatal(err)
		}
		for _, statement := range []string{
			"create table numbers as with recursive n (value) as (select 1 union all select value + 1 from n where value < 500) select value from n",
			"create table customers (id integer primary key, name text)", "create index names on customers (name)",
			"create table orders (id integer primary key, customer_id int references customers (id))",
			"create view recent as select * from orders", "create virtual table search using fts5 (body)",
			"insert into search select 'hello world ' || value from numbers limit 200",
			"insert into customers select value, printf('%0200d', value) from numbers",
			"insert into orders select value, value from numbers",
		} {
			if _, err := s.Run(t.Context(), statement, everything); err != nil {
				t.Fatalf("%s: %v", statement, err)
			}
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	build()
	good, err := os.ReadFile(whole)
	if err != nil {
		t.Fatal(err)
	}
	opened, broken, worked := 0, 0, 0
	for seed := range testkit.Seeds(t, 100) {
		random := rand.New(rand.NewPCG(seed, 4)) //nolint:gosec // only picks bytes
		bad := []byte(strings.Clone(string(good)))
		for range 1 + random.IntN(30) {
			at := random.IntN(len(bad))
			if random.IntN(2) == 0 { // the first pages say what everything else is
				at = random.IntN(min(len(bad), 2*4096))
			}
			bad[at] = byte(random.IntN(256))
		}
		if random.IntN(4) == 0 {
			bad = bad[:random.IntN(len(bad))]
		}
		path := filepath.Join(folder, "bad.db")
		if err := os.WriteFile(path, bad, 0o600); err != nil {
			t.Fatal(err)
		}
		begin := time.Now()
		ctx, stop := context.WithTimeout(t.Context(), 2*time.Second)
		session, err := Adapter{}.Open(ctx, file(path))
		if err != nil {
			broken++
			stop()
			continue
		}
		opened++
		try := func(_ any, err error) {
			if err != nil {
				broken++
			} else {
				worked++
			}
		}
		for _, statement := range []string{
			"select * from customers order by name", "select * from orders join customers on customers.id = customer_id", "select * from search where search match 'hello'",
			"select * from recent", "pragma integrity_check", "update customers set name = 'x' where id % 7 = 0", "delete from orders", "vacuum",
		} {
			try(session.Run(ctx, statement, db.Limit{Rows: 100, Bytes: 1 << 20}))
		}
		try(session.(db.Lister).Schema(ctx))
		try(session.(db.Inspector).About(ctx, db.Object{Kind: db.BaseTable, Namespace: "main", Name: "orders"}))
		try(session.(db.Inspector).Definition(ctx, db.Object{Kind: db.View, Namespace: "main", Name: "recent"}))
		try(session.(db.Explainer).Explain(ctx, "select * from customers"))
		if err := session.Close(); err != nil && errors.Is(err, context.Canceled) {
			t.Errorf("seed %d: closing: %v", seed, err)
		}
		stop()
		if took := time.Since(begin); took > 4*time.Second {
			t.Errorf("seed %d: took %v", seed, took)
		}
		for _, more := range []string{path + "-journal", path + "-wal", path + "-shm"} {
			if err := os.RemoveAll(more); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !testkit.Repeating() && (opened < 20 || broken < 20 || worked < 20) {
		t.Errorf("%d opened, %d calls failed and %d worked, so this proves little", opened, broken, worked)
	}
}
