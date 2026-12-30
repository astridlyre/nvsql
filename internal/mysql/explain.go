package mysql

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	driver "github.com/go-sql-driver/mysql"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// explained are the statements that MySQL has a plan for.
var explained = []string{"select", "with", "table", "values", "insert", "replace", "update", "delete"}

// measured are those that can run to be measured, if they change nothing.
var measured = []string{"select", "with", "table"}

// unknownFormat is the number of the error of servers that draw no trees: MySQL
// before 8.0.16 and MariaDB.
const unknownFormat = 1791

var planLimit = db.Limit{Rows: 10_000, Bytes: 16 << 20}

// Explain implements db.Explainer. The tree tells most, but there is none for
// most changes. Those get the older table.
func (s *session) Explain(ctx context.Context, statement string) ([]db.Step, error) {
	statement = sqltext.Bare(statement, syntax)
	result, err := s.runAfter(ctx, "explain format=tree ", statement, planLimit)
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
	result, err = s.runAfter(ctx, "explain format=traditional ", statement, planLimit)
	if err != nil {
		return nil, err
	}
	return readTable(result), nil
}

// Measure implements db.Measurer, for MySQL 8.0.18 and later. MySQL also accepts
// some statements that change tables here, so we refuse those.
func (s *session) Measure(ctx context.Context, statement string) ([]db.Step, error) {
	if sqltext.Changes(statement, syntax) || sqltext.Unfamiliar(statement, syntax) != "" {
		return nil, errors.New("not run, because it may change something")
	}
	result, err := s.runAfter(ctx, "explain analyze ", sqltext.Bare(statement, syntax), planLimit)
	if err != nil {
		return nil, err
	}
	if len(result.Rows) == 1 {
		if steps := readTree(result.Rows[0][0].Text); len(steps) > 0 {
			return steps, nil
		}
	}
	return nil, errors.New("the server measured nothing")
}

// treeLine is a step: "    -> Table scan on t  (cost=0.35..0.7 rows=2)", maybe
// with " (actual time=0.02..0.03 rows=2 loops=1)" or " (never executed)". Of two
// costs or times, the second is that of all rows.
var treeLine = regexp.MustCompile(`^( *)-> (.*?)` +
	`(?:  \(cost=(?:[^ ]+\.\.)?([^ )]+)(?: rows=([^ )]+))?\))?` +
	`(?:  ?\(actual time=(?:[^ ]+\.\.)?([^ )]+) rows=([^ )]+) loops=([^ )]+)\)|  ?(\(never executed\)))?$`)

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
			Depth: len(parts[1]) / treeIndent, Text: strings.TrimSpace(parts[2]), Does: workOf(parts[2]), Cost: estimate(parts[3]), Rows: estimate(parts[4]),
			Measured: readMeasured(parts[5], parts[6], parts[7], parts[8] != ""),
		})
	}
	for i := range steps { // a subquery has a name too, but its own steps below it
		if i+1 < len(steps) && steps[i+1].Depth > steps[i].Depth && slices.Contains(steps[i].Does, db.ReadsTable) {
			steps[i].Does = nil
		}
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

// works say what a step does, by the start of its text. Scans of something in <>
// are of a temporary table.
var works = []struct {
	text *regexp.Regexp
	work db.Work
}{
	{regexp.MustCompile(`^Table scan on [^<]`), db.ReadsTable},
	{regexp.MustCompile(`^(Covering i|I)ndex scan on `), db.ReadsIndex},
	{regexp.MustCompile(`^Sort`), db.Sorts},
	{regexp.MustCompile(`^(Temporary table|Aggregate using temporary table|Materialize|Union materialize)`), db.Stores},
	{regexp.MustCompile(`^(Hash$|Aggregate: )`), db.Gathers},
	{regexp.MustCompile(`^Limit`), db.StopsEarly},
	{regexp.MustCompile(`^Nested loop (semi|anti)join`), db.FindsFirst},
}

func workOf(text string) []db.Work {
	for _, w := range works {
		if w.text.MatchString(text) {
			return []db.Work{w.work}
		}
	}
	return nil
}

// extras say the same for the last column of the older table.
var extras = []struct {
	text string
	work db.Work
}{
	{"Using temporary", db.Stores},
	{"Using filesort", db.Sorts},
}

// readMeasured turns the time of one loop into that of all.
func readMeasured(millis, rows, loops string, never bool) db.Measured {
	if never {
		return db.Measured{Loops: db.Value{Kind: db.Number, Text: "0"}}
	}
	measured := db.Measured{Rows: estimate(rows), Loops: estimate(loops)}
	time, err := strconv.ParseFloat(millis, 64)
	count, problem := strconv.ParseFloat(loops, 64)
	if err == nil && problem == nil {
		measured.Millis = db.Value{Kind: db.Number, Text: strconv.FormatFloat(time*count, 'f', 3, 64)}
	}
	return measured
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
			does := workOf(text)
			for _, e := range extras {
				if strings.Contains(extra, e.text) {
					does = append(does, e.work)
				}
			}
			steps = append(steps, db.Step{Depth: depth, Text: text, Does: does, Rows: field["rows"]})
		}
	}
	return steps
}
