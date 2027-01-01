package mysql

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
)

// At the deadline the driver gives up, and we close the line. Whichever is first, what the
// user reads must be that it took too long, and not that the line is broken.
func TestTheDeadlineIsTheReason(t *testing.T) {
	var delay atomic.Int64
	target := through(t, func(int64) time.Duration { return time.Duration(delay.Load()) })
	session, err := Adapter{}.Open(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	delay.Store(int64(100 * time.Millisecond))
	table := db.Object{Namespace: "information_schema", Kind: db.View, Name: "TABLES"}
	for what, ask := range map[string]func(ctx context.Context) error{
		"connecting": func(ctx context.Context) error {
			opened, err := Adapter{}.Open(ctx, target)
			if err == nil {
				_ = opened.Close()
			}
			return err
		},
		"names":      func(ctx context.Context) error { _, err := session.(db.Lister).Schema(ctx); return err },
		"about":      func(ctx context.Context) error { _, err := session.(db.Inspector).About(ctx, table); return err },
		"definition": func(ctx context.Context) error { _, err := session.(db.Inspector).Definition(ctx, table); return err },
	} {
		t.Run(what, func(t *testing.T) {
			var wrong atomic.Int64
			var all sync.WaitGroup
			for range 8 { // at once, and not more, as the server has only so many connections
				all.Go(func() {
					for range 12 {
						ctx, stop := context.WithTimeout(t.Context(), 20*time.Millisecond)
						err := ask(ctx)
						stop()
						if !errors.Is(err, context.DeadlineExceeded) && wrong.Add(1) == 1 {
							t.Errorf("error = %v, want a timeout", err)
						}
					}
				})
			}
			all.Wait()
			if n := wrong.Load(); n > 0 {
				t.Logf("%d of 96 times", n)
			}
		})
	}
}
