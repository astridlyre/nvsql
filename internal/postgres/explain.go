package postgres

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

var (
	_ db.Explainer = (*session)(nil)
	_ db.Measurer  = (*session)(nil)
)

// explained are the statements that PostgreSQL has a plan for.
var explained = []string{"select", "with", "table", "values", "insert", "update", "delete", "merge"}

// measured are those that can run to be measured, if they change nothing.
var measured = []string{"select", "with", "table", "values"}

var planLimit = db.Limit{Rows: 10_000, Bytes: 16 << 20}

// Explain implements db.Explainer. It asks the session itself, as the tables may be
// temporary.
func (s *session) Explain(ctx context.Context, statement string) ([]db.Step, error) {
	var plan []db.Step
	err := s.Guard(ctx, func() error {
		var err error
		plan, err = s.plan(ctx, "explain (verbose, format json) ", statement)
		return err
	})
	return plan, err
}

// Measure implements db.Measurer. A function can change something without a word about it
// in the statement. So it may only read, and what it does anyway, such as with a temporary
// table, is undone.
func (s *session) Measure(ctx context.Context, statement string) ([]db.Step, error) {
	if sqltext.Against(sqltext.Measuring, statement, syntax) != (sqltext.Objection{}) {
		return nil, errors.New("not run, because it may change something")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	const run = "explain (analyze, verbose, format json) "
	before, after := []string{"begin read only"}, []string{"rollback"}
	switch s.status() {
	case inside:
		before = []string{"savepoint " + ours, "set transaction read only"}
		after = []string{"rollback to savepoint " + ours, "release savepoint " + ours}
	case failed: // PostgreSQL says so
		return s.plan(ctx, run, statement)
	}
	err := s.commands(before)
	var plan []db.Step
	if err == nil {
		plan, err = s.plan(ctx, run, statement)
	}
	if errors.Is(err, db.ErrSessionLost) {
		return nil, err
	}
	if err = errors.Join(err, s.commands(after)); err != nil {
		return nil, err
	}
	return plan, nil
}

func (s *session) commands(statements []string) error {
	for _, statement := range statements {
		if err := s.command(statement); err != nil {
			return err
		}
	}
	return nil
}

// plan asks for a plan, and for the sizes of the tables in it: PostgreSQL only says how
// many rows are left after filtering.
func (s *session) plan(ctx context.Context, before, statement string) ([]db.Step, error) {
	ask := func(statement string, columns int) (db.Result, error) {
		return db.Collect(planLimit, func(sink db.Sink) error {
			_, err := s.stream(ctx, statement, allRows, expecting(columns, sink))
			return err
		})
	}
	result, err := ask(before+sqltext.Bare(statement, syntax), 1)
	if err != nil {
		err = mistaken(err, before+statement)
		var mistake *db.MistakeError
		if errors.As(err, &mistake) {
			moved := *mistake
			moved.Mistake.At -= len(before)
			moved.Mistake.Found = moved.Mistake.Found && moved.Mistake.At >= 0
			return nil, &moved
		}
		return nil, err
	}
	var nodes []node
	for _, row := range result.Rows {
		more, err := readPlan(row[0].Text)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, more...)
	}
	if len(nodes) == 0 {
		return nil, errors.New("PostgreSQL has no plan for this: a rule replaces it with nothing")
	}
	catalog := map[relation]stored{}
	if relations := relationsOf(nodes); len(relations) > 0 {
		result, err := ask(sizes(relations), 4)
		if err != nil {
			return nil, err
		}
		for _, row := range result.Rows {
			known := stored{visible: row[3].Text == "true"}
			if rows, err := strconv.ParseFloat(row[2].Text, 64); err == nil && rows >= 0 {
				known.rows = number(rows)
			}
			catalog[relation{row[0].Text, row[1].Text}] = known
		}
	}
	return steps(nodes, catalog), nil
}

// relation is a table or an index.
type relation struct{ namespace, name string }

// stored is what the catalog knows about a relation.
type stored struct {
	rows    db.Value // null if never counted
	visible bool     // without its namespace
}

// temporary is what plans call the schema of temporary tables.
const temporary = "pg_temp"

func sizes(relations []relation) string {
	pairs := make([]string, len(relations))
	for i, r := range relations {
		pairs[i] = "(" + literal(r.namespace) + "," + literal(r.name) + ")"
	}
	return `select * from (
  select case when c.relnamespace = pg_my_temp_schema() then '` + temporary + `' else n.nspname end as namespace, c.relname::text as name,
    c.reltuples::float8::text, case when pg_table_is_visible(c.oid) then 'true' else 'false' end
  from pg_catalog.pg_class c join pg_catalog.pg_namespace n on n.oid = c.relnamespace
) known where (namespace, name) in (` + strings.Join(pairs, ",") + ")"
}

func literal(text string) string {
	if literal, ok := db.Literal(db.Value{Kind: db.Text, Text: text}, syntax); ok {
		return literal
	}
	return "null" // finds nothing
}

// node is a step as PostgreSQL describes it.
type node struct {
	Type      string `json:"Node Type"`
	Role      string `json:"Parent Relationship"`
	Subplan   string `json:"Subplan Name"`
	Parallel  bool   `json:"Parallel Aware"`
	Partial   string `json:"Partial Mode"`
	Strategy  string `json:"Strategy"`
	Operation string `json:"Operation"`
	Command   string `json:"Command"`
	Join      string `json:"Join Type"`
	Unique    bool   `json:"Inner Unique"`
	Direction string `json:"Scan Direction"`

	Schema   string `json:"Schema"`
	Table    string `json:"Relation Name"`
	Index    string `json:"Index Name"`
	Function string `json:"Function Name"`
	CTE      string `json:"CTE Name"`
	Alias    string `json:"Alias"`

	IndexCondition string   `json:"Index Cond"`
	TIDCondition   string   `json:"TID Cond"`
	HashCondition  string   `json:"Hash Cond"`
	MergeCondition string   `json:"Merge Cond"`
	SortKey        []string `json:"Sort Key"`
	GroupKey       []string `json:"Group Key"`
	OnlyIf         string   `json:"One-Time Filter"`
	JoinFilter     string   `json:"Join Filter"`
	Filter         string   `json:"Filter"`

	Rows float64 `json:"Plan Rows"`
	Cost float64 `json:"Total Cost"`

	GotRows    float64  `json:"Actual Rows"`
	Loops      *float64 `json:"Actual Loops"`
	Millis     float64  `json:"Actual Total Time"` // of one loop
	Filtered   float64  `json:"Rows Removed by Filter"`
	Rechecked  float64  `json:"Rows Removed by Index Recheck"`
	Partitions int      `json:"Planned Partitions"`
	Disk       int      `json:"Disk Usage"`
	Batches    int      `json:"Hash Batches"`

	Plans []node `json:"Plans"`
}

// readPlan reads the answer to EXPLAIN (FORMAT JSON). Rules can make several statements of
// one, and some of those have no plan.
func readPlan(text string) ([]node, error) {
	var statements []json.RawMessage
	if err := json.Unmarshal([]byte(text), &statements); err != nil {
		return nil, fmt.Errorf("read the plan: %w", err)
	}
	var nodes []node
	for _, statement := range statements {
		if !strings.HasPrefix(string(statement), "{") {
			continue
		}
		var explained struct{ Plan *node }
		if err := json.Unmarshal(statement, &explained); err != nil {
			return nil, fmt.Errorf("read the plan: %w", err)
		}
		if explained.Plan != nil {
			nodes = append(nodes, *explained.Plan)
		}
	}
	return nodes, nil
}

func relationsOf(nodes []node) []relation {
	var found []relation
	for _, n := range nodes {
		for _, name := range []string{n.Table, n.Index} {
			if name != "" && n.Schema != "" {
				found = append(found, relation{n.Schema, name})
			}
		}
		found = append(found, relationsOf(n.Plans)...)
	}
	return found
}

// steps lays out plans, with what the catalog knows.
func steps(nodes []node, catalog map[relation]stored) []db.Step {
	var found []db.Step
	for _, n := range nodes {
		found = append(found, stepsOf(withCTEs(n), 0, 1, catalog)...)
	}
	return found
}

// stepsOf also needs to know how many processes share the work. The time of a loop is an
// average, so that of all loops is spread over the processes.
func stepsOf(n node, depth int, processes float64, catalog map[relation]stored) []db.Step {
	does := workOf(n)
	step := db.Step{Depth: depth, Text: textOf(n, catalog), Does: does, Rows: number(n.Rows), Cost: number(n.Cost)}
	reads := slices.Contains(does, db.ReadsTable) || slices.Contains(does, db.ReadsIndex)
	if reads {
		step.Read = catalog[relation{n.Schema, cmp.Or(n.Index, n.Table)}].rows
	}
	loops := 0.0
	if n.Loops != nil {
		loops = *n.Loops
		step.Measured.Loops = number(loops)
	}
	if loops > 0 {
		step.Measured.Rows, step.Measured.Millis = number(n.GotRows), number(n.Millis*loops/processes)
		if left := n.Filtered + n.Rechecked; reads && left > 0 {
			step.Measured.Read = number(n.GotRows + left)
		}
	}
	found := []db.Step{step}
	// The first step below is where the rows come from, not a subquery.
	below := slices.Clone(n.Plans)
	slices.SortStableFunc(below, func(a, b node) int { return cmp.Compare(rank(a), rank(b)) })
	for _, child := range below {
		shared := processes
		switch {
		case child.Role == "InitPlan": // the leader does it alone
			shared = 1
		case strings.HasPrefix(n.Type, "Gather") && child.Loops != nil && loops > 0:
			shared = max(*child.Loops/loops, 1)
		}
		found = append(found, stepsOf(child, depth+1, shared, catalog)...)
	}
	return found
}

func rank(n node) int {
	if n.Subplan != "" {
		return 1
	}
	return 0
}

// withCTEs moves each CTE below the step that takes its rows. PostgreSQL has them further
// up, but their time is a part of that step's.
func withCTEs(n node) node {
	n.Plans = slices.Clone(n.Plans)
	for i := range n.Plans {
		n.Plans[i] = withCTEs(n.Plans[i])
	}
	for i := 0; i < len(n.Plans); {
		name, isCTE := strings.CutPrefix(n.Plans[i].Subplan, "CTE ")
		rest := slices.Delete(slices.Clone(n.Plans), i, i+1)
		if path, _ := reader(rest, name); isCTE && path != nil {
			n.Plans = placed(rest, path, n.Plans[i])
			continue
		}
		i++
	}
	return n
}

// reader finds the way to the step that reads a CTE: the one that took longest if there are
// several, since it had to wait for the rows, or else the first.
func reader(nodes []node, name string) (path []int, millis float64) {
	for i, n := range nodes {
		below, took := reader(n.Plans, name)
		if n.Type == "CTE Scan" && n.CTE == name && !slices.ContainsFunc(n.Plans, func(p node) bool { return p.Subplan == "CTE "+name }) {
			below, took = []int{}, 0
			if n.Loops != nil {
				took = n.Millis * *n.Loops
			}
		}
		if below != nil && (path == nil || took > millis) {
			path, millis = append([]int{i}, below...), took
		}
	}
	return path, millis
}

// placed puts a node below the one that the path leads to.
func placed(nodes []node, path []int, below node) []node {
	nodes = slices.Clone(nodes)
	n := &nodes[path[0]] // our own copy
	if len(path) == 1 {
		n.Plans = append(slices.Clone(n.Plans), below)
	} else {
		n.Plans = placed(n.Plans, path[1:], below)
	}
	return nodes
}

// works say what a step does. A sort of rows that are partly in order, and groups of sorted
// rows, need not wait for all of them.
var works = []struct {
	work db.Work
	does func(node) bool
}{
	{db.ReadsTable, func(n node) bool { return n.Type == "Seq Scan" }},
	{db.ReadsIndex, func(n node) bool {
		return (n.Type == "Index Scan" || n.Type == "Index Only Scan") && n.IndexCondition == ""
	}},
	{db.Shares, func(n node) bool { return n.Parallel && strings.HasSuffix(n.Type, "Scan") }},
	{db.Sorts, func(n node) bool { return n.Type == "Sort" }},
	{db.Gathers, func(n node) bool {
		return n.Type == "Hash" || (n.Type == "Aggregate" || n.Type == "SetOp") && n.Strategy != "Sorted"
	}},
	{db.Stores, func(n node) bool { return n.Partitions > 0 || n.Disk > 0 || n.Batches > 1 }}, // too much for the memory
	{db.StopsEarly, func(n node) bool { return n.Type == "Limit" || n.Type == "Merge Join" }},
	{db.Rereads, func(n node) bool { return n.Type == "Merge Join" && !n.Unique }},
	{db.FindsFirst, func(n node) bool {
		return n.Type == "Nested Loop" && (n.Unique || n.Join == "Semi" || n.Join == "Anti")
	}},
}

func workOf(n node) []db.Work {
	var found []db.Work
	for _, w := range works {
		if w.does(n) {
			found = append(found, w.work)
		}
	}
	return found
}

// strategies are the names that psql has for these, by type and strategy.
var strategies = map[[2]string]string{
	{"Aggregate", "Sorted"}: "GroupAggregate", {"Aggregate", "Hashed"}: "HashAggregate", {"Aggregate", "Mixed"}: "MixedAggregate",
	{"SetOp", "Hashed"}: "HashSetOp",
}

// title names a step as psql does, or people wouldn't find it in the manual.
func title(n node) string {
	name := cmp.Or(strategies[[2]string{n.Type, n.Strategy}], n.Type)
	if n.Join != "" && n.Join != "Inner" {
		name = strings.TrimSuffix(name, " Join") + " " + n.Join + " Join"
	}
	if n.Type == "ModifyTable" {
		name = n.Operation
	}
	if n.Partial == "Partial" || n.Partial == "Finalize" {
		name = n.Partial + " " + name
	}
	if n.Parallel {
		name = "Parallel " + name
	}
	if n.Command != "" {
		name += " " + n.Command
	}
	if n.Direction == "Backward" {
		name += " Backward"
	}
	return name
}

// textOf says all of a step on one line.
func textOf(n node, catalog map[relation]stored) string {
	text := title(n)
	if n.Subplan != "" {
		text = n.Subplan + ": " + text
	}
	source := name(cmp.Or(n.Table, n.Function, n.CTE, n.Alias))
	if n.Table != "" && n.Schema != "" && !catalog[relation{n.Schema, n.Table}].visible {
		source = name(n.Schema) + "." + source
	}
	if n.Alias != "" && n.Alias != cmp.Or(n.Table, n.Function, n.CTE, n.Alias) {
		source += " " + name(n.Alias)
	}
	index := name(n.Index)
	if source == "" {
		source, index = index, ""
	}
	if index != "" {
		text += " using " + index
	}
	if source != "" {
		text += " on " + source
	}
	var details []string
	for _, detail := range []struct{ label, text string }{
		{"", cmp.Or(n.IndexCondition, n.TIDCondition, n.HashCondition, n.MergeCondition, strings.Join(n.SortKey, ", "), strings.Join(n.GroupKey, ", "))},
		{"only if ", n.OnlyIf}, {"filter ", n.JoinFilter}, {"filter ", n.Filter},
	} {
		if detail.text != "" {
			details = append(details, detail.label+detail.text)
		}
	}
	if len(details) > 0 {
		text += ": " + strings.Join(details, ", ")
	}
	return breaks.ReplaceAllString(text, " ")
}

var (
	breaks = regexp.MustCompile(`[\n\r\t]+`) // in the texts of a statement
	plain  = regexp.MustCompile(`^[a-z_][a-z0-9_$]*$`)
)

// name writes a name as one would in a statement.
func name(text string) string {
	if text == "" || plain.MatchString(text) && !slices.Contains(reserved, text) {
		return text
	}
	return syntax.Quoted(text)
}

func number(n float64) db.Value {
	return db.Value{Kind: db.Number, Text: strconv.FormatFloat(n, 'f', -1, 64)}
}
