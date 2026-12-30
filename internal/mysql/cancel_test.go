package mysql

import (
	"context"
	"errors"
	"io"
	"maps"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
)

// late leads to the test server, but what the first connection sends takes a while to
// arrive once the delay is set. Others, such as a request to cancel, overtake it.
func late(t *testing.T, delay *atomic.Int64) (port string) {
	t.Helper()
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for first := true; ; first = false {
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
					if first {
						time.Sleep(time.Duration(delay.Load()))
					}
					if _, problem := server.Write(buffer[:n]); err != nil || problem != nil {
						return
					}
				}
			}()
		}
	}()
	_, port, _ = net.SplitHostPort(listener.Addr().String())
	return port
}

// MySQL forgets a KILL QUERY that comes before the statement. So one that overtakes it
// must not be the only one.
func TestKillOvertakesTheStatement(t *testing.T) {
	var delay atomic.Int64
	target := server(t)
	target.Fields = maps.Clone(target.Fields)
	target.Fields["port"], target.Fields["tls"] = late(t, &delay), "false"
	session, err := Adapter{}.Open(t.Context(), target)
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
