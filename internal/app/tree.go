package app

import (
	"cmp"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unsafe"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/keymap"
)

// Node names a line of the sidebar by its place in the tree, so that it stays
// the same line when the tree changes around it. The fields from Namespace on
// are empty below the level of the node; one with none of them is a connection.
type Node struct {
	Profile   int    // index into State.Profiles
	Namespace string // also empty for the group of the other namespaces
	Group     string
	Name      string // of a table, a view, a procedure and so on
	Column    string
}

// TreeRow is a line of the sidebar.
type TreeRow struct {
	Node   Node
	Depth  int
	Label  string
	Detail string // the number of things in a group, the type of a column
}

// group is a kind of things in a namespace.
type group struct {
	title  string
	kind   db.ObjectKind
	keys   keymap.Context // at one of the things
	always bool           // in the current namespace, even if there are none
	open   bool           // until the user closes it
}

var groups = []group{
	{title: "Tables", kind: db.BaseTable, keys: keymap.Table, always: true, open: true},
	{title: "Views", kind: db.View, keys: keymap.Table},
	{title: "Materialized views", kind: db.MaterializedView, keys: keymap.Table},
	{title: "Functions", kind: db.Function, keys: keymap.Routine},
	{title: "Procedures", kind: db.Procedure, keys: keymap.Routine},
	{title: "Events", kind: db.Event, keys: keymap.Routine},
}

// groupOf returns the group a node is in or stands for. It is empty for others.
func groupOf(node Node) group {
	at := slices.IndexFunc(groups, func(g group) bool { return g.title == node.Group })
	if at < 0 {
		return group{}
	}
	return groups[at]
}

// contents lists the things of one kind in a namespace. Only tables and views
// have columns.
func contents(schema db.Schema, namespace string, kind db.ObjectKind) []db.Table {
	var found []db.Table
	for _, table := range schema.Tables {
		if table.Namespace == namespace && table.Object().Kind == kind {
			found = append(found, table)
		}
	}
	for _, object := range schema.Objects {
		if object.Namespace == namespace && object.Kind == kind {
			found = append(found, db.Table{Namespace: namespace, Name: object.Name})
		}
	}
	return found
}

// otherNamespaces lists all but the current one by name.
func otherNamespaces(schema db.Schema) []string {
	seen := map[string]bool{schema.Current: true}
	var others []string
	add := func(namespace string) {
		if !seen[namespace] {
			seen[namespace] = true
			others = append(others, namespace)
		}
	}
	for _, table := range schema.Tables {
		add(table.Namespace)
	}
	for _, object := range schema.Objects {
		add(object.Namespace)
	}
	slices.SortFunc(others, func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
	})
	return others
}

// parent returns the node a level up. A connection is its own.
func parent(node Node, schema db.Schema) Node {
	switch {
	case node.Column != "":
		node.Column = ""
	case node.Name != "":
		node.Name = ""
	case node.Group != "":
		node.Group = ""
		if node.Namespace == schema.Current {
			node.Namespace = ""
		}
	case node.Namespace != "":
		return Node{Profile: node.Profile, Group: schema.Others}
	}
	return node
}

// isOpen says whether what is below a node shows.
func isOpen(state State, node Node) bool {
	if opened, chosen := state.Opened[node]; chosen {
		return opened
	}
	switch {
	case node.Name != "":
		return false
	case node.Group == "":
		return node.Namespace == "" // a connection
	case node.Namespace == "" && node.Group == state.Schema.Others:
		return state.Schema.Current == "" // there is nothing else to see
	}
	return groupOf(node).open
}

// Tree returns the lines of the sidebar: the connections, or whatever is open of
// the database.
func Tree(state State) []TreeRow {
	if state.lines.fit(state) {
		return state.lines.rows
	}
	return tree(state, func(node Node) bool { return isOpen(state, node) })
}

// lines are those of the sidebar, with what they were made from. As we never change a
// state in place, the same slices and maps mean that nothing is different.
type lines struct {
	rows    []TreeRow
	profile int
	schema  db.Schema
	opened  map[Node]bool
}

func (l lines) fit(state State) bool {
	return l.rows != nil && !ListsConnections(state) && l.profile == state.Connection.Profile &&
		l.schema.Current == state.Schema.Current && l.schema.Others == state.Schema.Others &&
		identical(l.schema.Tables, state.Schema.Tables) && identical(l.schema.Objects, state.Schema.Objects) &&
		reflect.ValueOf(l.opened).Pointer() == reflect.ValueOf(state.Opened).Pointer()
}

func identical[T any](a, b []T) bool {
	return len(a) == len(b) && unsafe.SliceData(a) == unsafe.SliceData(b)
}

// tree is Tree with another idea of what is open.
func tree(state State, open func(Node) bool) []TreeRow {
	if !ListsConnections(state) {
		return databaseRows(state, Node{Profile: state.Connection.Profile}, open)
	}
	rows := make([]TreeRow, len(state.Profiles))
	for i, profile := range state.Profiles {
		rows[i] = TreeRow{Node: Node{Profile: i}, Label: profile.Name}
	}
	return rows
}

// databaseRows lists what is in the current namespace, and the others in a group of
// their own.
func databaseRows(state State, connection Node, open func(Node) bool) []TreeRow {
	schema := state.Schema
	var rows []TreeRow
	if schema.Current != "" {
		node := connection
		node.Namespace = schema.Current
		rows = groupRows(state, node, 0, open)
	}

	others := otherNamespaces(schema)
	if len(others) == 0 {
		return rows
	}
	heading := connection
	heading.Group = schema.Others
	rows = append(rows, TreeRow{Node: heading, Depth: 0, Label: schema.Others, Detail: strconv.Itoa(len(others))})
	if !open(heading) {
		return rows
	}
	for _, name := range others {
		node := connection
		node.Namespace = name
		rows = append(rows, TreeRow{Node: node, Depth: 1, Label: name})
		if open(node) {
			rows = append(rows, groupRows(state, node, 2, open)...)
		}
	}
	return rows
}

// groupRows lists what a namespace contains. Groups without anything are left
// out.
func groupRows(state State, namespace Node, depth int, open func(Node) bool) []TreeRow {
	var rows []TreeRow
	for _, group := range groups {
		things := contents(state.Schema, namespace.Namespace, group.kind)
		expected := group.always && namespace.Namespace == state.Schema.Current
		if len(things) == 0 && !expected {
			continue
		}
		node := namespace
		node.Group = group.title
		rows = append(rows, TreeRow{Node: node, Depth: depth, Label: group.title, Detail: strconv.Itoa(len(things))})
		if open(node) {
			rows = append(rows, thingRows(node, things, depth+1, open)...)
		}
	}
	return rows
}

func thingRows(group Node, things []db.Table, depth int, open func(Node) bool) []TreeRow {
	rows := make([]TreeRow, 0, len(things))
	for _, thing := range things {
		node := group
		node.Name = thing.Name
		rows = append(rows, TreeRow{Node: node, Depth: depth, Label: thing.Name})
		if !open(node) {
			continue
		}
		for _, column := range thing.Columns {
			child := node
			child.Column = column.Name
			rows = append(rows, TreeRow{Node: child, Depth: depth + 1, Label: column.Name, Detail: column.Type})
		}
	}
	return rows
}

// SelectedRow returns the index of the selected line, or -1.
func SelectedRow(state State, rows []TreeRow) int {
	return slices.IndexFunc(rows, func(row TreeRow) bool { return row.Node == state.Selected })
}

// fitSidebar keeps the selection on a line that exists, going up from one that
// is gone, and scrolls it into sight.
func fitSidebar(state State) State {
	if len(state.Profiles) == 0 {
		return state
	}
	state.Selected.Profile = clamp(state.Selected.Profile, len(state.Profiles)-1)
	rows := Tree(state)
	state.lines = lines{}
	if !ListsConnections(state) {
		state.lines = lines{rows, state.Connection.Profile, state.Schema, state.Opened}
	}
	at := SelectedRow(state, rows)
	for at < 0 {
		above := parent(state.Selected, state.Schema)
		if above == state.Selected { // it was in none of these
			break
		}
		state.Selected = above
		at = SelectedRow(state, rows)
	}
	switch {
	case at < 0 && len(rows) == 0: // an empty database, or one we don't know yet
		state.Selected, state.SidebarTop = Node{Profile: state.Connection.Profile}, 0
		return state
	case at < 0:
		at = 0
		state.Selected = rows[at].Node
	}
	if inside, visible := insideOf(state, Sidebar); visible {
		state.SidebarTop = grid.ScrollRows(state.SidebarTop, at, ListHeight(inside), len(rows))
	}
	return state
}

func setOpen(state State, node Node, open bool) State {
	opened := map[Node]bool{}
	maps.Copy(opened, state.Opened)
	opened[node] = open
	state.Opened = opened
	return state
}

func openNode(state State) State {
	if state.Selected.Column != "" {
		return state
	}
	return setOpen(state, state.Selected, true)
}

// closeNode closes the selected node. If it is closed already, or has nothing
// to close, it goes up to the one it is in.
func closeNode(state State) State {
	if state.Selected.Column == "" && isOpen(state, state.Selected) {
		return setOpen(state, state.Selected, false)
	}
	if above := parent(state.Selected, state.Schema); above.Group != "" { // or there is no line for it
		state.Selected = above
	}
	return state
}

// toggleNode opens or closes. On a column it closes the table.
func toggleNode(state State) State {
	if state.Selected.Column != "" {
		return closeNode(closeNode(state))
	}
	return setOpen(state, state.Selected, !isOpen(state, state.Selected))
}
