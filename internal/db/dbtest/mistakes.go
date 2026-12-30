package dbtest

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// Mistakes checks that we find the place an error is about: the one between « and
// ». It is the same place in the plan of a statement.
func Mistakes(t *testing.T, session db.Session, syntax sqltext.Syntax, statements map[string]string) {
	t.Helper()
	for marked, message := range statements {
		statement := strings.NewReplacer("«", "", "»", "").Replace(marked)
		check := func(how string, err error) {
			t.Helper()
			var problem *db.MistakeError
			if !errors.As(err, &problem) {
				t.Errorf("%s %s: got %v", how, marked, err)
				return
			}
			start, end := sqltext.Locate(statement, problem.Mistake, syntax)
			if got := statement[:start] + "«" + statement[start:end] + "»" + statement[end:]; got != marked {
				t.Errorf("%s %v\ngot  %s\nwant %s\nfrom %+v", how, err, got, marked, problem.Mistake)
			}
			if !strings.Contains(problem.Mistake.Message, message) || strings.Contains(problem.Mistake.Message, "manual") {
				t.Errorf("%s %s: message %q, want %q", how, marked, problem.Mistake.Message, message)
			}
		}
		_, err := session.Run(timeout(t), statement, plenty)
		check("running", err)
		if explainer, ok := session.(db.Explainer); ok && slices.Contains(syntax.Explained, sqltext.FirstWord(statement, syntax)) {
			_, err := explainer.Explain(timeout(t), statement)
			check("explaining", err)
		}
		if measurer, ok := session.(db.Measurer); ok && slices.Contains(syntax.Measured, sqltext.FirstWord(statement, syntax)) && !sqltext.Changes(statement, syntax) &&
			(syntax.MeasuresSafely || sqltext.Unfamiliar(statement, syntax) == "") {
			_, err := measurer.Measure(timeout(t), statement)
			check("measuring", err)
		}
	}
}
