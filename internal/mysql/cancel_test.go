package mysql

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
)

// through leads to the test server, but what a connection sends takes as long to arrive as
// delay says for it. The first connection is 1.
func through(t *testing.T, delay func(connection int64) time.Duration) db.Target {
	t.Helper()
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for number := int64(1); ; number++ {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			server, err := new(net.Dialer).DialContext(context.Background(), "tcp", "127.0.0.1:3399")
			if err != nil {
				_ = client.Close()
				return
			}
			go func() {
				_, _ = io.Copy(client, server)
				_ = client.Close()
			}()
			go func() {
				defer func() { _ = server.Close() }()
				buffer := make([]byte, 1<<16)
				for {
					n, err := client.Read(buffer)
					time.Sleep(delay(number))
					if _, problem := server.Write(buffer[:n]); err != nil || problem != nil {
						return
					}
				}
			}()
		}
	}()
	target := server(t)
	target.Fields = maps.Clone(target.Fields)
	_, target.Fields["port"], _ = net.SplitHostPort(listener.Addr().String())
	target.Fields["tls"] = "false"
	return target
}

// MySQL forgets a KILL QUERY that comes before the statement. So one that overtakes it
// must not be the only one.
func TestKillOvertakesTheStatement(t *testing.T) {
	var delay atomic.Int64
	session, err := Adapter{}.Open(t.Context(), through(t, func(connection int64) time.Duration {
		if connection > 1 {
			return 0 // a request to stop overtakes the first one
		}
		return time.Duration(delay.Load())
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	for _, wait := range []time.Duration{60 * time.Millisecond, 300 * time.Millisecond} {
		delay.Store(int64(wait))
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		_, err := session.Run(ctx, "select sleep(20)", db.Limit{Rows: 1, Bytes: 100})
		cancel()
		delay.Store(0)
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, db.ErrSessionLost) {
			t.Fatalf("%v late: %v", wait, err)
		}
	}
}

// A firewall may forget a connection that has been idle, and tells nobody. One from
// looking up names must not be what we send the KILL over.
func TestKillNeedsNoOldConnection(t *testing.T) {
	var newest, forgotten atomic.Int64
	session, err := Adapter{}.Open(t.Context(), through(t, func(connection int64) time.Duration {
		newest.Store(max(newest.Load(), connection))
		if 1 < connection && connection <= forgotten.Load() {
			return time.Minute
		}
		return 0
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if _, err := session.(db.Lister).Schema(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second time, also the one that killed the first is old
		if forgotten.Store(newest.Load()); newest.Load() < 2 {
			t.Fatal("no second connection to forget")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		begin := time.Now()
		_, err = session.Run(ctx, "select sleep(20)", db.Limit{Rows: 1, Bytes: 100})
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, db.ErrSessionLost) || time.Since(begin) > killTimeout {
			t.Fatalf("after %v: %v", time.Since(begin), err)
		}
	}
}

// A procedure can fail after its first rows have arrived.
func TestProceduresThatFailLater(t *testing.T) {
	session, err := Adapter{}.Open(t.Context(), server(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	name := fmt.Sprintf("fails_later_%d", time.Now().UnixNano())
	run := func(statement string, rows int) (db.Result, error) {
		return session.Run(t.Context(), statement, db.Limit{Rows: rows, Bytes: 1 << 20})
	}
	if _, err := run("create procedure "+name+"(fails int) begin select repeat('x', 20000) union all select repeat('y', 20000); with recursive n (i) as (select 1 union all select i + 1 from n where i < 1000) select count(*) + @counted into @counted from n a, n b, n c where c.i <= 3; if fails then signal sqlstate '45000' set message_text = 'the second half failed'; end if; select 3; end", 9); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = run("drop procedure "+name, 9) }()
	if _, err := run("set @counted = 0", 9); err != nil {
		t.Fatal(err)
	}
	for _, rows := range []int{9, 1} { // the rows are so long that the server sends them before it goes on
		if result, err := run("call "+name+"(1)", rows); err == nil || !strings.Contains(err.Error(), "the second half failed") {
			t.Errorf("limit %d: %d rows, %v", rows, len(result.Rows), err)
		}
		if result, err := run("call "+name+"(0)", rows); err != nil || len(result.Rows) != min(rows, 2) || result.Others != 1 {
			t.Errorf("limit %d, without a failure: %d rows, %d others, %v", rows, len(result.Rows), result.Others, err)
		}
	}
	if got, err := run("select 1", 9); err != nil || got.Others != 0 {
		t.Errorf("a single result: %d others, %v", got.Others, err)
	}
	if got, err := run("select @counted = 4 * 3000000", 9); err != nil || got.Rows[0][0].Text != "1" {
		t.Errorf("it was cut short: %+v, %v", got.Rows, err)
	}
}

// A server may have no room for the connection that sends the KILL. Then only giving up on
// the session ends a big result, as the driver would read all the rest of it.
func TestCancelWithoutAKill(t *testing.T) {
	const big = "select /*+ no_bnl() */ a.help_topic_id from mysql.help_topic a, mysql.help_topic b, mysql.help_topic c"
	for name, limit := range map[string]int{"enough read": 3, "still reading": 1 << 30} {
		t.Run(name, func(t *testing.T) {
			opened, err := Adapter{}.Open(t.Context(), server(t))
			if err != nil {
				t.Fatal(err)
			}
			s := opened.(*session)
			t.Cleanup(func() { _ = s.Close() })
			nowhere, err := connect(with(server(t), "port", "1"))
			if err != nil {
				t.Fatal(err)
			}
			s.killer = sql.OpenDB(nowhere)
			ctx, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
			defer stop()
			done := make(chan error, 1)
			go func() {
				_, err := s.Run(ctx, big, db.Limit{Rows: limit, Bytes: 1 << 40})
				done <- err
			}()
			select {
			case err := <-done:
				if !errors.Is(err, db.ErrSessionLost) {
					t.Errorf("says %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("still running")
			}
		})
	}
}

// The driver waits for the end of an answer without looking at the time.
func TestOpeningEndsInTime(t *testing.T) {
	target := with(server(t), "tls", "false")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		client, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = client.Close() }()
		server, err := net.Dial("tcp", net.JoinHostPort(target.Fields["host"], target.Fields["port"]))
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = server.Close() }()
		var asked atomic.Bool
		go func() {
			defer func() { _ = client.Close() }()
			for buffer := make([]byte, 1<<16); ; {
				n, err := server.Read(buffer)
				if err != nil {
					return
				}
				if asked.Load() {
					n -= 3 // of the packet that ends the answer
				}
				if _, err := client.Write(buffer[:n]); err != nil {
					return
				}
			}
		}()
		for buffer := make([]byte, 1<<16); ; {
			n, err := client.Read(buffer)
			if err != nil {
				return
			}
			asked.Store(bytes.Contains(buffer[:n], []byte("connection_id()")))
			if _, err := server.Write(buffer[:n]); err != nil {
				return
			}
		}
	}()
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	ctx, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer stop()
	done := make(chan error, 1)
	go func() {
		session, err := Adapter{}.Open(ctx, with(target, "port", port))
		if session != nil {
			_ = session.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("it says that it is connected")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("still connecting")
	}
}
