package sqlite

import (
	"context"
	"errors"
	"regexp"
	"strings"

	driver "zombiezen.com/go/sqlite"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// complaints say how errors without a position name what they are about.
var complaints = []struct {
	text   *regexp.Regexp
	clause sqltext.Clause
}{
	{regexp.MustCompile(`no such table: (.+)$`), sqltext.Tables},
	{regexp.MustCompile(`table .+ has no column named (.+)$`), sqltext.Fields},
	{regexp.MustCompile(`no such column: (.+)$`), ""},
	{regexp.MustCompile(`ambiguous column name: (.+)$`), ""},
}

// preamble is what the driver and SQLite put before the message itself.
var preamble = regexp.MustCompile(`^sqlite: \w+: (\d+:\d+: )?(SQL logic error: |constraint failed: )?`)

// runAfter runs a statement with something before it. Mistakes are those in the
// statement.
func (s *session) runAfter(ctx context.Context, before, statement string, limit db.Limit) (db.Result, error) {
	result, err := s.run(ctx, before+statement, limit)
	return result, mistaken(err, before, statement)
}

// mistaken adds to an error of SQLite what it says about the statement.
func mistaken(err error, before, statement string) error {
	if err == nil || driver.ErrCode(err) == driver.ResultError && !strings.HasPrefix(err.Error(), "sqlite: ") || errors.Is(err, context.Canceled) {
		return err
	}
	text := err.Error()
	mistake := sqltext.Mistake{Message: preamble.ReplaceAllString(text, "")}
	if at, ok := driver.ErrorOffset(err); ok && at >= len(before) {
		mistake.Found, mistake.At = true, at-len(before)
	} else if strings.HasSuffix(text, "incomplete input") {
		mistake.Found, mistake.At = true, len(statement)
	}
	for _, c := range complaints {
		if parts := c.text.FindStringSubmatch(text); parts != nil {
			mistake.Name, mistake.Clause = parts[1], c.clause
			break
		}
	}
	return &db.MistakeError{Err: err, Mistake: mistake}
}
