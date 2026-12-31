package postgres

import (
	"context"
	"encoding/binary"
	"io"
	"maps"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
)

// garbling stands between us and the test server. Once it is on, it changes the rows that
// the server sends, but so that the driver takes them.
func garbling(t *testing.T, change func(row []byte) []byte) (db.Target, *atomic.Bool) {
	t.Helper()
	target := good(t)
	target.Fields = maps.Clone(target.Fields)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	address := net.JoinHostPort(target.Fields["host"], target.Fields["port"])
	on := new(atomic.Bool)
	pass := func(client, server net.Conn) {
		defer func() { _ = client.Close() }()
		head := make([]byte, 5) // the kind and the length of a message
		for {
			if _, err := io.ReadFull(server, head); err != nil {
				return
			}
			body := make([]byte, binary.BigEndian.Uint32(head[1:])-4)
			if _, err := io.ReadFull(server, body); err != nil {
				return
			}
			if head[0] == 'D' && on.Load() {
				if body = change(body); body == nil {
					continue
				}
			}
			if _, err := client.Write(append(head[:5:5], body...)); err != nil {
				return
			}
		}
	}
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial("tcp", address)
			if err != nil {
				_ = client.Close()
				return
			}
			go func() {
				_, _ = io.Copy(server, client)
				_ = server.Close()
			}()
			go pass(client, server)
		}
	}()
	_, target.Fields["port"], _ = net.SplitHostPort(listener.Addr().String())
	target.Fields["tls"] = "false"
	return target, on
}

// Whoever reads the answer to one of our questions takes values out of its rows. If one
// isn't there, that is an error of the server, and nothing that may end nvsql.
func TestGarbledAnswers(t *testing.T) {
	setUp, err := Adapter{}.Open(t.Context(), good(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = setUp.Close() })
	run := func(statement string) {
		t.Helper()
		if _, err := setUp.Run(context.WithoutCancel(t.Context()), statement, db.Limit{Rows: 1, Bytes: 1000}); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	drop := "drop schema if exists garbled cascade"
	run(drop)
	t.Cleanup(func() { run(drop) })
	for _, statement := range []string{
		"create schema garbled",
		"create table garbled.a (id int generated always as identity primary key, name text not null)", "comment on table garbled.a is 'x'",
		"create table garbled.b (a int references garbled.a (id))", "create policy p on garbled.a", "create index i on garbled.a (name)",
		"create view garbled.v as select * from garbled.a", "create materialized view garbled.m as select * from garbled.a",
		"create function garbled.f() returns trigger language plpgsql as 'begin return null; end'", "create procedure garbled.p() language sql as 'select 1'",
		"create trigger t after insert on garbled.a for each row execute function garbled.f()",
	} {
		run(statement)
	}
	questions := map[string]func(ctx context.Context, s *session) error{
		"schema": func(ctx context.Context, s *session) error { _, err := s.Schema(ctx); return err },
		"about": func(ctx context.Context, s *session) error {
			_, err := s.About(ctx, db.Object{Namespace: "garbled", Kind: db.BaseTable, Name: "a"})
			return err
		},
		"explain": func(ctx context.Context, s *session) error {
			_, err := s.Explain(ctx, "select * from garbled.a")
			return err
		},
		"trace": func(ctx context.Context, s *session) error {
			_, err := s.Trace(ctx, "select * from garbled.v", 2)
			return err
		},
		"count": func(ctx context.Context, s *session) error {
			_, err := s.Count(ctx, "select * from garbled.a", 0)
			return err
		},
	}
	for name, object := range map[string]db.Object{
		"a": {Kind: db.BaseTable}, "v": {Kind: db.View}, "m": {Kind: db.MaterializedView}, "f()": {Kind: db.Function}, "p()": {Kind: db.Procedure}, "t": {Kind: db.Trigger, Of: "a"},
	} {
		object.Namespace, object.Name = "garbled", name
		questions["definition of "+name] = func(ctx context.Context, s *session) error { _, err := s.Definition(ctx, object); return err }
	}
	for how, change := range map[string]func([]byte) []byte{
		"a value less": func(row []byte) []byte {
			if row[1] > 0 {
				row[1]--
			}
			return row
		},
		"no values": func(row []byte) []byte { return append([]byte{0, 0}, row[2:]...) },
		"no rows":   func([]byte) []byte { return nil },
	} {
		target, on := garbling(t, change)
		for name, ask := range questions {
			t.Run(how+"/"+name, func(t *testing.T) {
				opened, err := Adapter{}.Open(t.Context(), target)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = opened.Close() }()
				ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
				defer stop()
				if err := ask(ctx, opened.(*session)); err != nil {
					t.Fatalf("as it should be: %v", err)
				}
				on.Store(true)
				defer on.Store(false)
				if err := ask(ctx, opened.(*session)); err == nil && how != "no rows" {
					t.Error("it says that all is well")
				}
			})
		}
	}
}
