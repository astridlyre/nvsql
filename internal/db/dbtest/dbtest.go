// Package dbtest holds the tests that every database adapter must pass.
package dbtest

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
)

// Subject is an adapter and what the tests need to exercise it.
type Subject struct {
	Adapter db.Adapter
	// Good is a target that works.
	Good db.Target
	// Broken are targets that can't work, for reasons other than the password.
	Broken map[string]db.Target
	// Objects says how to create a thing of each kind the database has besides
	// tables and views; %s stands for its name. May be empty.
	Objects map[db.ObjectKind]string
	// Arguments is what follows the name of a routine in a list, if anything.
	Arguments string
	// Trigger creates a trigger, and Untrigger drops it, with <name>, <table> and the
	// name of an <other> table. They are written as in MySQL if left empty.
	Trigger, Untrigger string
	// Vague says that two rows of one table in a statement can't be told apart.
	Vague bool
	// Values are queries for a single value, and what they must give.
	Values map[string]db.Value
	// Filled is what follows the name in CREATE TABLE. The database gives a value
	// to columns with names that start with "auto", and to no others.
	Filled string
	// Types are what the database calls the types it has under another name than in
	// these tests, in pairs of the name here and there.
	Types []string
	// Slow runs for many seconds. Endless gives more rows than anyone can read.
	Slow, Endless string
}

// Run checks an adapter against the contract in package db.
func Run(t *testing.T, subject Subject) {
	t.Run("description", func(t *testing.T) { Describes(t, subject.Adapter) })
	t.Run("open, ping, close", subject.opens)
	t.Run("wrong password", subject.rejectsPassword)
	t.Run("broken targets", subject.reportsBroken)
	t.Run("cancelled", subject.honoursCancel)
	t.Run("values", subject.keepsValues)
	t.Run("literals", subject.writesValues)
	t.Run("session", subject.keepsSession)
	t.Run("one at a time", subject.queues)
	t.Run("transactions", subject.knowsTransactions)
	t.Run("sparing transactions", subject.sparesTransactions)
	t.Run("limits", subject.stopsAtLimits)
	t.Run("cancelled query", subject.cancelsQueries)
	t.Run("cancelling at any moment", subject.cancelsCleanly)
	t.Run("errors", subject.reportsErrors)
	t.Run("streaming", subject.streams)
	t.Run("counting", subject.counts)
	t.Run("schema", subject.listsSchema)
	t.Run("filled columns", subject.knowsFilledColumns)
	t.Run("inspecting", subject.inspectsTables)
	t.Run("relations", subject.knowsRelations)
	t.Run("explaining", subject.explains)
	t.Run("measuring", subject.measures)
	t.Run("tracing", subject.traces)
	t.Run("objects", subject.findsObjects)
	t.Run("completing", subject.completes)
	t.Run("reshaping", subject.knowsWhatChangesSchema)
	t.Run("changes", subject.knowsWhatChanges)
	t.Run("bad lines", subject.survives)
}

// Describes checks an adapter's description. It needs no database.
func Describes(t *testing.T, adapter db.Adapter) {
	description := adapter.Describe()
	if description.Name == "" || description.Name != strings.ToLower(description.Name) {
		t.Errorf("name %q should be lower case and not empty", description.Name)
	}
	// These have a meaning of their own in the config file.
	seen := []string{"name", "adapter", "password", "setup", "setup_timeout", "auto_reconnect", "count_rows", "history"}
	for _, name := range []string{description.Host, description.Port} {
		if name != "" && !slices.ContainsFunc(description.Fields, func(f db.Field) bool { return f.Name == name }) {
			t.Errorf("the address needs a field %q, which doesn't exist", name)
		}
	}
	for _, field := range description.Fields {
		if field.Name == "" || slices.Contains(seen, field.Name) {
			t.Errorf("field name %q is empty, reserved or used twice", field.Name)
		}
		seen = append(seen, field.Name)
		if need := field.Needs; need[0] != "" && !slices.ContainsFunc(description.Fields, func(f db.Field) bool {
			return f.Name == need[0] && slices.Contains(f.Choices, need[1])
		}) {
			t.Errorf("%s needs %s = %q, which doesn't exist", field.Name, need[0], need[1])
		}
		if field.Default == "" {
			continue
		}
		if field.Required {
			t.Errorf("%s is required, so its default is never used", field.Name)
		}
		if _, err := strconv.Atoi(field.Default); field.Number && err != nil {
			t.Errorf("%s: default %q is not a number", field.Name, field.Default)
		}
		if len(field.Choices) > 0 && !slices.Contains(field.Choices, field.Default) {
			t.Errorf("%s: default %q is not one of %q", field.Name, field.Default, field.Choices)
		}
	}
}

func (s Subject) opens(t *testing.T) {
	opening, opened := context.WithCancel(timeout(t))
	session, err := s.Adapter.Open(opening, s.Good)
	opened()
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	ctx := timeout(t) // the context given to Open is only for opening
	if err := session.Ping(ctx); err != nil {
		t.Errorf("Ping: %v", err)
	}
	if err := session.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if err := session.Ping(ctx); err == nil {
		t.Error("Ping works after Close")
	}
	if err := session.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
}

func (s Subject) rejectsPassword(t *testing.T) {
	if !s.Adapter.Describe().Password {
		t.Skip("takes no password")
	}
	const wrong = "certainly-not-the-password"
	for _, password := range []string{wrong, ""} {
		target := db.Target{Fields: maps.Clone(s.Good.Fields), Password: db.NewSecret(password)}
		session, err := s.Adapter.Open(timeout(t), target)
		if err == nil {
			_ = session.Close()
			t.Fatalf("a wrong password was accepted")
		}
		if !errors.Is(err, db.ErrPasswordRejected) {
			t.Errorf("error %q is not ErrPasswordRejected", err)
		}
		if strings.Contains(err.Error(), wrong) {
			t.Errorf("the error gives the password away: %v", err)
		}
	}
}

func (s Subject) reportsBroken(t *testing.T) {
	for name, target := range s.Broken {
		t.Run(name, func(t *testing.T) {
			session, err := s.Adapter.Open(timeout(t), target)
			if err == nil {
				_ = session.Close()
				t.Fatal("no error")
			}
			if errors.Is(err, db.ErrPasswordRejected) {
				t.Errorf("blames the password: %v", err)
			}
			if strings.TrimSpace(err.Error()) == "" {
				t.Error("the error says nothing")
			}
		})
	}
}

func (s Subject) honoursCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	begin := time.Now()
	if session, err := s.Adapter.Open(ctx, s.Good); err == nil {
		_ = session.Close()
		t.Error("Open ignores a cancelled context")
	}
	if took := time.Since(begin); took > time.Second {
		t.Errorf("took %v to notice", took)
	}
}

func timeout(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}
