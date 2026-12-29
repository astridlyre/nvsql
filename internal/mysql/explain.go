package mysql

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	driver "github.com/go-sql-driver/mysql"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// explained are the statements that MySQL has a plan for.
var explained = []string{"select", "with", "table", "values", "insert", "replace", "update", "delete"}

// unknownFormat is the number of the error of servers that draw no trees: MySQL
// before 8.0.16 and MariaDB.
const unknownFormat = 1791

var planLimit = db.Limit{Rows: 10_000, Bytes: 16 << 20}

// Explain implements db.Explainer. The tree tells most, but there is none for
// most changes. Those get the older table.
func (s *session) Explain(ctx context.Context, statement string) ([]db.Step, error) {
	statement = sqltext.Bare(statement, syntax)
	result, err := s.Run(ctx, "explain format=tree "+statement, planLimit)
	var problem *driver.MySQLError
	noTree := errors.As(err, &problem) && problem.Number == unknownFormat
	if err != nil && !noTree {
		return nil, err
	}
	if !noTree && len(result.Rows) == 1 {
		if steps := readTree(result.Rows[0][0].Text); len(steps) > 0 {
			return steps, nil
		}
	}
	result, err = s.Run(ctx, "explain format=traditional "+statement, planLimit)
	if err != nil {
		return nil, err
	}
	return readTable(result), nil
}

// treeLine is a step: "    -> Table scan on t  (cost=0.35..0.7 rows=2)". Of two
// costs, the second is that of all rows.
var treeLine = regexp.MustCompile(`^( *)-> (.*?)(?:  \(cost=(?:[^ .]*(?:\.[^ .]+)?\.\.)?([^ )]+)(?: rows=([^ )]+))?\))?$`)

// readTree reads the answer to EXPLAIN FORMAT=TREE. It is empty if there is no
// tree in it.
func readTree(text string) []db.Step {
	var steps []db.Step
	for _, line := range joinSteps(strings.Split(strings.TrimRight(text, "\n"), "\n")) {
		parts := treeLine.FindStringSubmatch(line)
		if parts == nil {
			return nil
		}
		steps = append(steps, db.Step{
			Depth: len(parts[1]) / treeIndent, Text: strings.TrimSpace(parts[2]), Cost: estimate(parts[3]), Rows: estimate(parts[4]),
		})
	}
	return steps
}

const treeIndent = 4

// joinSteps puts steps on one line each. Texts in a statement can have line
// breaks, and what follows may look like a step, but not with this indent: a
// step is at most one deeper than the one before.
func joinSteps(lines []string) []string {
	var steps []string
	deepest := 0
	for _, line := range lines {
		rest := strings.TrimLeft(line, " ")
		indent := len(line) - len(rest)
		if strings.HasPrefix(rest, "-> ") && indent%treeIndent == 0 && indent <= deepest || len(steps) == 0 {
			steps, deepest = append(steps, line), indent+treeIndent
			continue
		}
		steps[len(steps)-1] += " " + line
	}
	return steps
}

// estimate turns 1.02e+6 into 1020000.
func estimate(text string) db.Value {
	number, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return db.Value{}
	}
	return db.Value{Kind: db.Number, Text: strconv.FormatFloat(number, 'f', -1, 64)}
}

// changes name the statements that change a table.
var changes = map[string]string{"UPDATE": "Update ", "DELETE": "Delete from ", "INSERT": "Insert into ", "REPLACE": "Replace into "}

// accesses say in the words of the tree how rows are found.
var accesses = map[string]string{
	"ALL": "Table scan", "index": "Index scan", "range": "Index range scan", "ref": "Index lookup",
	"eq_ref": "Single-row index lookup", "const": "Single row", "system": "Single row", "index_merge": "Index merge",
}

// readTable makes steps from the answer to EXPLAIN FORMAT=TRADITIONAL, which has
// a row for each table.
func readTable(result db.Result) []db.Step {
	var steps []db.Step
	depth := 0
	for _, row := range result.Rows {
		field := map[string]db.Value{}
		for i, name := range result.Columns {
			field[strings.ToLower(name)] = row[i]
		}
		kind, table, extra := field["select_type"].Text, field["table"].Text, field["extra"].Text
		change, changing := changes[kind]
		if changing {
			steps, depth = append(steps, db.Step{Text: change + table}), 1
		}
		text := ""
		if access := field["type"].Text; access != "" && (!changing || field["rows"].Kind != db.Null) {
			text = accesses[access]
			if text == "" {
				text = access
			}
			text += " on " + table
			if key := field["key"].Text; key != "" {
				text += " using " + key
			}
		}
		if !changing && kind != "SIMPLE" && kind != "PRIMARY" {
			text += " (" + strings.ToLower(kind) + ")"
		}
		text = strings.Trim(text+": "+extra, ": ")
		if text != "" {
			steps = append(steps, db.Step{Depth: depth, Text: text, Rows: field["rows"]})
		}
	}
	return steps
}
