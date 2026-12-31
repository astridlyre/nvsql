package mysql

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	driver "github.com/go-sql-driver/mysql"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

const syntaxError = 1064

// near is how a syntax error quotes the statement: from the mistake on, but no
// more than some 80 characters.
var near = regexp.MustCompile(`(?s) near '(.*)' at line (\d+)$`)

// complaints say how other errors name what they are about. The second group is
// the clause.
var complaints = map[uint16]struct {
	text  *regexp.Regexp
	about sqltext.Mistake
}{
	1049: {regexp.MustCompile(`^Unknown database '(.+)'()$`), sqltext.Mistake{Clause: sqltext.Tables, Owner: true}},
	1050: {regexp.MustCompile(`^Table '(.+)' already exists()$`), sqltext.Mistake{Clause: sqltext.Tables}},
	1051: {regexp.MustCompile(`^Unknown table '(.+)'()$`), sqltext.Mistake{Owner: true}},
	1052: {regexp.MustCompile(`^Column '(.+)' in '?(.+?)'? is ambiguous$`), sqltext.Mistake{}},
	1054: {regexp.MustCompile(`^Unknown column '(.+)' in '(.+)'$`), sqltext.Mistake{}},
	1109: {regexp.MustCompile(`^Unknown table '(.+)' in (.+)$`), sqltext.Mistake{Owner: true}},
	1146: {regexp.MustCompile(`^Table '(.+)' doesn't exist()$`), sqltext.Mistake{Clause: sqltext.Tables}},
	1305: {regexp.MustCompile(`^(?:FUNCTION|PROCEDURE) (.+) does not exist()$`), sqltext.Mistake{}},
}

var clauses = map[string]sqltext.Clause{
	"field list": sqltext.Fields, "where clause": sqltext.Filter, "on clause": sqltext.Joining,
	"group statement": sqltext.Grouping, "having clause": sqltext.Having, "order clause": sqltext.Ordering,
}

// mistaken adds to an error of MySQL what it says about the statement. That was
// sent with something before it.
func mistaken(err error, before, statement string) error {
	var refusal *driver.MySQLError
	if !errors.As(err, &refusal) {
		return err
	}
	mistake := sqltext.Mistake{Message: refusal.Message}
	if parts := near.FindStringSubmatch(refusal.Message); parts != nil && refusal.Number == syntaxError {
		mistake.Message = "syntax error"
		if parts[1] == "" {
			mistake.Message = "syntax error: something is missing at the end"
		}
		line, _ := strconv.Atoi(parts[2]) // the pattern lets only digits through
		if at, ok := quotedAt(before+statement, parts[1], line); ok && at >= len(before) {
			mistake.Found, mistake.At = true, at-len(before)
		}
	}
	if complaint, ok := complaints[refusal.Number]; ok {
		if parts := complaint.text.FindStringSubmatch(refusal.Message); parts != nil {
			mistake.Name, mistake.Clause, mistake.Owner = parts[1], complaint.about.Clause, complaint.about.Owner
			if clause, ok := clauses[parts[2]]; ok {
				mistake.Clause = clause
			}
		}
	}
	return &db.MistakeError{Err: err, Mistake: mistake}
}

// quotedAt finds what a syntax error quotes: the end of the statement, or a piece
// that was cut off. The line is that of its start.
func quotedAt(sent, quote string, line int) (at int, ok bool) {
	onLine := func(at int) bool { return strings.Count(sent[:at], "\n") == line-1 }
	if at := len(sent) - len(quote); strings.HasSuffix(sent, quote) && onLine(at) {
		return at, true
	}
	quote = strings.TrimRight(quote, "?\uFFFD") // half a character
	if quote == "" {
		return 0, false
	}
	for start := 0; ; {
		i := strings.Index(sent[start:], quote)
		if i < 0 {
			return at, ok
		}
		if onLine(start + i) {
			if ok {
				return 0, false // it could be either
			}
			at, ok = start+i, true
		}
		start += i + 1
	}
}
