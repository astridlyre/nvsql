package app

import (
	"cmp"

	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/sqltext"
)

// markMistake shows in the editor what is wrong with a statement. The results
// have the whole message.
func markMistake(state State, run Run, mistake sqltext.Mistake) []Effect {
	if run.Place.Buffer == 0 {
		return nil
	}
	start, end := sqltext.Locate(run.Statement, mistake, currentProfile(state).Syntax)
	return []Effect{MarkMistake{
		Place: run.Place, Statement: run.Statement, Start: start, End: end,
		Message: grid.Clean(cmp.Or(mistake.Message, run.Problem)),
	}}
}
