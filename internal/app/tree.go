package app

import (
	"maps"
	"slices"
	"strconv"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
)

// Node names a line of the sidebar by its place in the tree, so that it stays
// the same line when the tree changes around it. The fields from Namespace on
// are empty below the level of the node; one with none of them is a connection.
type Node struct {
	Profile   int    // index into State.Profiles
	Namespace string // also empty for the group of the other namespaces
	Group     string
	Table     string
	Column    string
}

// TreeRow is a line of the sidebar.
type TreeRow struct {
	Node   Node
	Depth  int
	Label  string
	Detail string // the number of things in a group, the type of a column
}

// groups are the kinds of things in a namespace. A group without any is left
// out, but the current namespace always shows its tables.
var groups = []struct {
	title  string
	has    func(db.Table) bool
	always bool
	open   bool // until the user closes it
}{
	{title: "Tables", has: func(t db.Table) bool { return !t.View }, always: true, open: true},
	{title: "Views", has: func(t db.Table) bool { return t.View }},
}

// parent returns the node a level up. A connection is its own.
func parent(node Node, schema db.Schema) Node {
	switch {
	case node.Column != "":
		node.Column = ""
	case node.Table != "":
		node.Table = ""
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
	case node.Table != "":
		return false
	case node.Group == "":
		return node.Namespace == "" // a connection
	case node.Namespace == "" && node.Group == state.Schema.Others:
		return state.Schema.Current == "" // there is nothing else to see
	}
	for _, group := range groups {
		if group.title == node.Group {
			return group.open
		}
	}
	return false
}

// Tree returns the lines of the sidebar: the connections and, below the current
// one, whatever is open of its database.
func Tree(state State) []TreeRow {
	var rows []TreeRow
	for i, profile := range state.Profiles {
		node := Node{Profile: i}
		rows = append(rows, TreeRow{Node: node, Label: profile.Name})
		if isBrowsable(state, i) && isOpen(state, node) {
			rows = append(rows, databaseRows(state, node)...)
		}
	}
	return rows
}

// isBrowsable says whether a connection has a database to look into.
func isBrowsable(state State, profile int) bool {
	return state.Connection.Status == Connected && state.Connection.Profile == profile
}

// databaseRows lists the current namespace right below the connection, and the
// others in a group of their own.
func databaseRows(state State, connection Node) []TreeRow {
	schema := state.Schema
	var rows []TreeRow
	if schema.Current != "" {
		node := connection
		node.Namespace = schema.Current
		rows = groupRows(state, node, 1)
	}

	var others []string
	for _, table := range schema.Tables {
		if table.Namespace != schema.Current && (len(others) == 0 || others[len(others)-1] != table.Namespace) {
			others = append(others, table.Namespace)
		}
	}
	others = unique(others)
	if len(others) == 0 {
		return rows
	}
	heading := connection
	heading.Group = schema.Others
	rows = append(rows, TreeRow{Node: heading, Depth: 1, Label: schema.Others, Detail: strconv.Itoa(len(others))})
	if !isOpen(state, heading) {
		return rows
	}
	for _, name := range others {
		node := connection
		node.Namespace = name
		rows = append(rows, TreeRow{Node: node, Depth: 2, Label: name})
		if isOpen(state, node) {
			rows = append(rows, groupRows(state, node, 3)...)
		}
	}
	return rows
}

// unique drops repeated names and keeps the order.
func unique(names []string) []string {
	seen := map[string]bool{}
	return slices.DeleteFunc(names, func(name string) bool {
		known := seen[name]
		seen[name] = true
		return known
	})
}

// groupRows lists what a namespace contains.
func groupRows(state State, namespace Node, depth int) []TreeRow {
	var rows []TreeRow
	for _, group := range groups {
		var tables []db.Table
		for _, table := range state.Schema.Tables {
			if table.Namespace == namespace.Namespace && group.has(table) {
				tables = append(tables, table)
			}
		}
		expected := group.always && namespace.Namespace == state.Schema.Current
		if len(tables) == 0 && !expected {
			continue
		}
		node := namespace
		node.Group = group.title
		rows = append(rows, TreeRow{Node: node, Depth: depth, Label: group.title, Detail: strconv.Itoa(len(tables))})
		if isOpen(state, node) {
			rows = append(rows, tableRows(state, node, tables, depth+1)...)
		}
	}
	return rows
}

func tableRows(state State, group Node, tables []db.Table, depth int) []TreeRow {
	rows := make([]TreeRow, 0, len(tables))
	for _, table := range tables {
		node := group
		node.Table = table.Name
		rows = append(rows, TreeRow{Node: node, Depth: depth, Label: table.Name})
		if !isOpen(state, node) {
			continue
		}
		for _, column := range table.Columns {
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
	at := SelectedRow(state, rows)
	for at < 0 {
		state.Selected = parent(state.Selected, state.Schema)
		at = SelectedRow(state, rows)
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
	state.Selected = parent(state.Selected, state.Schema)
	return state
}

// toggleNode opens or closes. On a column it closes the table.
func toggleNode(state State) State {
	if state.Selected.Column != "" {
		return closeNode(closeNode(state))
	}
	return setOpen(state, state.Selected, !isOpen(state, state.Selected))
}
