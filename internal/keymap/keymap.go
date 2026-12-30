// Package keymap holds key bindings as data and turns key presses into actions.
package keymap

import (
	"slices"
	"strings"
)

// Context says where a binding applies.
type Context string

const (
	// Grid is the pane with the rows of a result.
	Grid Context = "grid"
	// Looking is the same for a table the user looks into from the sidebar.
	Looking Context = "looking"
	// Waiting is the same pane while a query runs.
	Waiting Context = "waiting"
	// Overview is the table of statements that ran together.
	Overview Context = "overview"
	// History is the list of what ran before.
	History Context = "history"
	// Saved is the list of saved queries.
	Saved Context = "saved"
	// Titling is the prompt for the name of a query.
	Titling Context = "titling"
	// Deleting is the question whether to delete a query.
	Deleting Context = "deleting"
	// Detail is the same pane while it shows something about a table.
	Detail Context = "detail"
	// Referring is that, at a value that refers to a row of another table.
	Referring Context = "referring"
	// Leading is the same in the user's own result, which has no way back.
	Leading Context = "leading"
	// Linked is the same, at a row that leads somewhere.
	Linked Context = "linked"
	// List is the sidebar, at a connection to choose.
	List Context = "list"
	// Switching is the same while a connection is open: nothing happens to it until
	// the user chooses another.
	Switching Context = "switching"
	// Branch is the sidebar, at something that opens and closes.
	Branch Context = "branch"
	// Table is the sidebar, at a table, a view or one of their columns.
	Table Context = "table"
	// Routine is the sidebar, at a procedure or an event: code without columns.
	Routine Context = "routine"
	// Record is the same pane while it shows one whole row.
	Record Context = "record"
	// Prompt is a pane that asks for text. Like Neovim's command line, it
	// takes every key that types something.
	Prompt Context = "prompt"
	// Confirming is any pane while we ask whether to run a statement. Every key
	// that isn't bound here means no.
	Confirming Context = "confirming"
	// Abandoning is the same for ending an open transaction.
	Abandoning Context = "abandoning"
	// Naming is any pane while we ask for the name of a file. It takes every key
	// that types something.
	Naming Context = "naming"
	// Replacing is any pane while we ask whether to replace a file. Every key
	// that isn't bound here means no.
	Replacing Context = "replacing"
	// Searching is any pane while we ask what to look for. It takes every key that
	// types something.
	Searching Context = "searching"
	// Filtering is a list while we ask what to show of it. It takes every key too.
	Filtering Context = "filtering"
	// Query is the query pane while Neovim is ready for commands.
	Query Context = "query"
	// Reading is the query pane in a tab that only shows something.
	Reading Context = "reading"
	// Typing is the query pane while text is typed. Every key goes to Neovim,
	// so nothing is bound here.
	Typing Context = "typing"
	// Stopped is the query pane when Neovim is not running.
	Stopped Context = "stopped"
	// Stuck is the query pane when Neovim runs, but doesn't answer. What isn't bound here
	// still goes there, as ctrl+c may end what keeps it.
	Stuck Context = "stuck"
)

// Action is what the user meant by a key sequence. Config files name the actions
// that Change accepts, so renaming one of those breaks them.
type Action string

const (
	FocusLeft        Action = "focus left"
	FocusDown        Action = "focus down"
	FocusUp          Action = "focus up"
	FocusRight       Action = "focus right"
	FocusPrevious    Action = "focus previous"
	ToggleZoom       Action = "toggle zoom"
	HidePane         Action = "hide pane"
	OpenCommandLine  Action = "open command line"
	RestartEditor    Action = "restart editor"
	SelectNext       Action = "select next"
	SelectPrevious   Action = "select previous"
	SelectFirst      Action = "select first"
	SelectLast       Action = "select last"
	SelectPageDown   Action = "half page down"
	SelectPageUp     Action = "half page up"
	Refresh          Action = "refresh"
	ShowKeys         Action = "show keys"
	Toggle           Action = "open or close"
	Open             Action = "expand"
	Close            Action = "collapse"
	ShowRows         Action = "show first rows"
	ShowAbout        Action = "show about"
	EnterAbout       Action = "enter about"
	JumpToRow        Action = "jump to row"
	Follow           Action = "follow link"
	ShowDefinition   Action = "show definition"
	Back             Action = "back"
	ShowHistory      Action = "show history"
	ShowSaved        Action = "show saved"
	SaveEntry        Action = "save query as"
	DeleteQuery      Action = "delete query"
	PutStatement     Action = "put in query"
	PutBlock         Action = "put block in query"
	OpenStatement    Action = "open result"
	OpenRecord       Action = "show whole row"
	NextRow          Action = "next row"
	PreviousRow      Action = "previous row"
	OpenSearch       Action = "search"
	OpenSearchUp     Action = "search backwards"
	AcceptSearch     Action = "accept search"
	OpenFilter       Action = "filter"
	AcceptFilter     Action = "accept filter"
	CancelFilter     Action = "cancel filter"
	CancelSearch     Action = "cancel search"
	FindNext         Action = "find next"
	FindPrevious     Action = "find previous"
	CloseTab         Action = "close definition" // carried out by Neovim
	Choose           Action = "connect"
	SwitchConnection Action = "switch connection"
	Disconnect       Action = "disconnect"
	Submit           Action = "submit"
	Cancel           Action = "cancel"
	GiveUp           Action = "give up connecting"
	EraseLetter      Action = "erase letter"
	EraseAll         Action = "erase all"
	NextColumn       Action = "next column"
	PreviousColumn   Action = "previous column"
	FirstColumn      Action = "first column"
	LastColumn       Action = "last column"
	CopyValue        Action = "copy value"
	CopyJSON         Action = "copy row as JSON"
	CopyCSV          Action = "copy row as CSV"
	CopyMarkdown     Action = "copy row as Markdown"
	CopyAllJSON      Action = "copy all rows as JSON"
	CopyAllCSV       Action = "copy all rows as CSV"
	CopyAllMarkdown  Action = "copy all rows as Markdown"
	RunStatement     Action = "run statement"     // carried out by Neovim
	ExplainStatement Action = "explain statement" // carried out by Neovim
	MeasureStatement Action = "measure statement" // carried out by Neovim
	CancelQuery      Action = "cancel query"
	ConfirmRun       Action = "confirm run"
	DeclineRun       Action = "decline run"
	ExportJSON       Action = "export JSON"
	ExportCSV        Action = "export CSV"
	SaveFile         Action = "save file"
	ReplaceFile      Action = "replace file"
	KeepFile         Action = "keep file"
	CancelSaving     Action = "cancel saving"
	CompleteFolder   Action = "complete folder"
	EraseNext        Action = "erase next letter"
	EraseWord        Action = "erase word"
	EraseBefore      Action = "erase before"
	CursorLeft       Action = "cursor left"
	CursorRight      Action = "cursor right"
	CursorStart      Action = "cursor to start"
	CursorEnd        Action = "cursor to end"
	Quit             Action = "quit"
)

// Binding maps key sequences to an action. Keys use Bubble Tea's names, and
// the keys of a sequence are separated by a space: "ctrl+w h". The first
// sequence is the one shown in hints.
type Binding struct {
	In     []Context
	Keys   []string
	Action Action
	Help   string
	Hint   bool      // worth showing all the time
	Inside []Context // where Neovim gets the keys and acts on them; we only describe them
}

// Entry describes one or more bindings that belong together.
type Entry struct{ Keys, Help string }

// Section is a part of the page with all keys.
type Section struct {
	Title   string
	Entries []Entry
}

// families are what bindings do, if what follows in their help only says to what.
// Where a first key leads to nothing but such a family, a hint shows only that; the
// rest follows once the key is typed.
var families = []string{"copy", "export"}

// family returns the first key of a sequence and the family it stands for, or "" if
// it stands for none.
func family(bindings []Binding, in Context, keys string) (first, name string) {
	first, _, more := strings.Cut(keys, " ")
	if !more {
		return "", ""
	}
	for _, name := range families {
		if !slices.ContainsFunc(bindings, func(b Binding) bool {
			return b.appliesIn(in) && !strings.HasPrefix(b.Help, name+" ") &&
				slices.ContainsFunc(b.Keys, func(keys string) bool { return strings.HasPrefix(keys, first+" ") })
		}) {
			return first, name
		}
	}
	return "", ""
}

// Next describes what can follow the keys typed so far: "h j k l", "move".
func Next(bindings []Binding, in Context, pending string) []Entry {
	var groups []group
	for _, binding := range bindings {
		i := slices.IndexFunc(binding.Keys, func(keys string) bool { return strings.HasPrefix(keys, pending+" ") })
		if i >= 0 && binding.appliesIn(in) {
			_, name := family(bindings, in, binding.Keys[i])
			groups = add(groups, "", binding.Keys[i][len(pending)+1:], strings.TrimPrefix(binding.Help, name+" "))
		}
	}
	return entries(groups, " ")
}

// Guide describes all bindings, but not those for a pane that asks something:
// it shows them itself.
func Guide(bindings []Binding) []Section {
	groups := make([][]group, len(sections))
	told := map[Entry]bool{} // once is enough
	for _, binding := range bindings {
		entry := Entry{Keys: binding.Keys[0], Help: binding.Help}
		if told[entry] {
			continue
		}
		for _, section := range sections {
			if !slices.ContainsFunc(section.in, func(in Context) bool { return !binding.appliesIn(in) }) {
				first := slices.IndexFunc(sections, func(s place) bool { return s.title == section.title })
				groups[first], told[entry] = addBinding(groups[first], binding), true
				break
			}
		}
	}
	var guide []Section
	for i, section := range sections {
		if len(groups[i]) > 0 {
			guide = append(guide, Section{Title: section.title, Entries: entries(groups[i], "/")})
		}
	}
	return guide
}

type place struct {
	title string
	in    []Context
}

// sections says where a binding is listed: in the first section whose contexts
// it all has. Those with the same title become one.
var sections = []place{
	{"Everywhere", []Context{Grid, Query}},
	{"Outside the query", []Context{Grid, Waiting, List}},
	{"Lists and results", []Context{Grid, List}},
	{"Results", []Context{Grid}},
	{"Several statements", []Context{Overview}},
	{"History, saved queries", []Context{History}},
	{"History, saved queries", []Context{Saved}},
	{"Whole row", []Context{Record}},
	{"Connections", []Context{List}},
	{"Tables", []Context{Table}},
	{"Procedures, events", []Context{Routine}},
	{"Query", []Context{Query}},
}

// group collects the keys that share a prefix and a description.
type group struct {
	prefix, help string
	keys         []string
}

func addBinding(groups []group, binding Binding) []group {
	keys := binding.Keys[0]
	split := strings.LastIndex(keys, " ") + 1
	return add(groups, keys[:split], keys[split:], binding.Help)
}

func add(groups []group, prefix, key, help string) []group {
	for i := range groups {
		if groups[i].prefix == prefix && groups[i].help == help {
			groups[i].keys = append(groups[i].keys, key)
			return groups
		}
	}
	return append(groups, group{prefix, help, []string{key}})
}

func entries(groups []group, separator string) []Entry {
	var list []Entry
	for _, g := range groups {
		separator := separator
		if slices.Contains(g.keys, separator) { // it would look like one of them
			separator = " "
		}
		list = append(list, Entry{Keys: g.prefix + strings.Join(g.keys, separator), Help: g.help})
	}
	return list
}

var (
	// panels are the panes outside the editor.
	panels = []Context{Grid, Looking, Referring, Leading, Overview, History, Saved, Detail, Linked, Record, Waiting, List, Switching, Branch, Table, Routine}
	// lists are the panes with something to move through.
	lists = []Context{List, Switching, Branch, Table, Routine, Grid, Looking, Referring, Leading, Overview, History, Saved, Detail, Linked, Record}
	// tables are the panes with columns.
	tables = []Context{Grid, Looking, Referring, Leading, Overview, History, Saved, Detail, Linked}
	// rows are the panes with rows of a table.
	rows = []Context{Grid, Looking, Referring, Leading, Overview, History, Saved, Detail, Linked, Record}
	// tree is the sidebar, below a connection.
	tree = []Context{Branch, Table, Routine}
	// nodes is the part of it that opens and closes.
	nodes = []Context{Branch, Table}
	// editor is where the keys go to Neovim.
	editor = []Context{Query, Reading}
	// asking are the panes that ask something. Their keys never change.
	asking = []Context{Prompt, Confirming, Abandoning, Deleting, Naming, Replacing, Titling, Searching, Filtering}
	// typing are the prompts with a cursor.
	typing = []Context{Naming, Titling, Searching, Filtering}
	// moving is where ctrl+w moves between panes.
	moving = []Context{Grid, Looking, Referring, Leading, Overview, History, Saved, Detail, Linked, Record, Waiting, List, Switching, Branch, Table, Routine, Query, Reading, Stopped, Stuck}
)

// Default is the built-in keymap. Treat it as read-only. The status line shows
// hints in this order and drops the last ones when space runs out.
var Default = []Binding{
	{In: []Context{List, Switching}, Keys: []string{"enter"}, Action: Choose, Help: "connect", Hint: true},
	{In: []Context{Switching}, Keys: []string{"esc", "q", "ctrl+o"}, Action: Back, Help: "back", Hint: true},
	{In: nodes, Keys: []string{"enter"}, Action: Toggle, Help: "open, close", Hint: true},
	{In: nodes, Keys: []string{"l", "right"}, Action: Open, Help: "open, close"},
	{In: tree, Keys: []string{"h", "left"}, Action: Close, Help: "open, close"},
	{In: []Context{Table}, Keys: []string{"p"}, Action: ShowRows, Help: "first rows", Hint: true},
	{In: []Context{Table}, Keys: []string{"i"}, Action: ShowAbout, Help: "about", Hint: true},
	{In: []Context{Table}, Keys: []string{"I"}, Action: EnterAbout, Help: "about"},
	{In: []Context{Table}, Keys: []string{"s"}, Action: ShowDefinition, Help: "create table", Hint: true},
	{In: []Context{Routine}, Keys: []string{"s", "enter"}, Action: ShowDefinition, Help: "definition", Hint: true},
	// In a grid there is nothing to go back to, but this is where people look.
	{In: []Context{Grid, Leading, List, Branch, Table, Routine}, Keys: []string{"esc"}, Action: Back, Help: "back"},
	{In: []Context{Looking, Referring, History, Saved, Detail, Linked}, Keys: []string{"esc", "q", "ctrl+o"}, Action: Back, Help: "back", Hint: true},
	{In: []Context{Table, Routine}, Keys: []string{"ctrl+l"}, Action: Refresh, Help: "refresh names"},
	{In: []Context{Branch}, Keys: []string{"ctrl+l"}, Action: Refresh, Help: "refresh names", Hint: true},
	// Vim's file browsers go up a level with this key. In the list it does nothing.
	{In: []Context{List, Switching}, Keys: []string{"-"}, Action: SwitchConnection, Help: "connections"},
	{In: tree, Keys: []string{"-"}, Action: SwitchConnection, Help: "connections", Hint: true},
	{In: []Context{List, Table, Routine}, Keys: []string{"X"}, Action: Disconnect, Help: "disconnect"},
	{In: []Context{Switching, Branch}, Keys: []string{"X"}, Action: Disconnect, Help: "disconnect", Hint: true},
	{In: []Context{Query}, Keys: []string{"enter"}, Action: RunStatement, Help: "run", Hint: true, Inside: editor},
	{In: []Context{Query}, Keys: []string{"g K"}, Action: ExplainStatement, Help: "explain", Hint: true, Inside: editor},
	{In: moving, Keys: []string{"g l"}, Action: ShowHistory, Help: "history", Inside: editor},
	{In: moving, Keys: []string{"g s"}, Action: ShowSaved, Help: "saved", Inside: editor},
	{In: []Context{Query}, Keys: []string{"g enter"}, Action: MeasureStatement, Help: "run and explain", Inside: editor},
	{In: []Context{Reading}, Keys: []string{"q"}, Action: CloseTab, Help: "close", Hint: true, Inside: editor},
	{In: []Context{Waiting}, Keys: []string{"ctrl+c"}, Action: CancelQuery, Help: "cancel", Hint: true},
	{In: []Context{Query, Reading, Stuck, Grid, Looking, Referring, Leading, Overview, History, Saved, Detail, Linked, Record}, Keys: []string{"ctrl+c"}, Action: CancelQuery, Help: "cancel"},
	{In: []Context{List, Switching, Branch, Table, Routine}, Keys: []string{"ctrl+c"}, Action: GiveUp, Help: "cancel"},
	{In: []Context{Prompt}, Keys: []string{"enter"}, Action: Submit, Help: "connect", Hint: true},
	{In: []Context{Prompt}, Keys: []string{"esc", "ctrl+c"}, Action: Cancel, Help: "cancel", Hint: true},
	{In: []Context{Prompt}, Keys: []string{"backspace", "ctrl+h"}, Action: EraseLetter, Help: "erase"},
	{In: []Context{Prompt}, Keys: []string{"ctrl+u", "ctrl+w"}, Action: EraseAll, Help: "erase all"},
	{In: []Context{Confirming}, Keys: []string{"y"}, Action: ConfirmRun, Help: "run", Hint: true},
	{In: []Context{Confirming}, Keys: []string{"n", "esc", "ctrl+c"}, Action: DeclineRun, Help: "cancel", Hint: true},
	{In: []Context{Deleting}, Keys: []string{"y"}, Action: ConfirmRun, Help: "delete", Hint: true},
	{In: []Context{Deleting}, Keys: []string{"n", "esc", "ctrl+c"}, Action: DeclineRun, Help: "keep", Hint: true},
	{In: []Context{Abandoning}, Keys: []string{"y"}, Action: ConfirmRun, Help: "roll back", Hint: true},
	{In: []Context{Abandoning}, Keys: []string{"n", "esc", "ctrl+c"}, Action: DeclineRun, Help: "stay", Hint: true},
	{In: []Context{Naming}, Keys: []string{"enter"}, Action: SaveFile, Help: "export", Hint: true},
	{In: []Context{Naming}, Keys: []string{"tab"}, Action: CompleteFolder, Help: "folders", Hint: true},
	{In: []Context{Titling}, Keys: []string{"enter"}, Action: SaveFile, Help: "save", Hint: true},
	{In: []Context{Naming, Titling}, Keys: []string{"esc", "ctrl+c"}, Action: CancelSaving, Help: "cancel", Hint: true},
	{In: []Context{Searching}, Keys: []string{"enter"}, Action: AcceptSearch, Help: "go there", Hint: true},
	{In: []Context{Searching}, Keys: []string{"esc", "ctrl+c"}, Action: CancelSearch, Help: "cancel", Hint: true},
	{In: []Context{Filtering}, Keys: []string{"enter"}, Action: AcceptFilter, Help: "to the list", Hint: true},
	{In: []Context{Filtering}, Keys: []string{"esc", "ctrl+c"}, Action: CancelFilter, Help: "cancel", Hint: true},
	{In: []Context{Filtering}, Keys: []string{"down", "ctrl+n"}, Action: SelectNext, Help: "down, up"},
	{In: []Context{Filtering}, Keys: []string{"up", "ctrl+p"}, Action: SelectPrevious, Help: "down, up"},
	{In: typing, Keys: []string{"backspace", "ctrl+h"}, Action: EraseLetter, Help: "erase"},
	{In: typing, Keys: []string{"delete"}, Action: EraseNext, Help: "erase"},
	{In: typing, Keys: []string{"ctrl+w"}, Action: EraseWord, Help: "erase word"},
	{In: typing, Keys: []string{"ctrl+u"}, Action: EraseBefore, Help: "erase all"},
	{In: typing, Keys: []string{"left"}, Action: CursorLeft, Help: "move"},
	{In: typing, Keys: []string{"right"}, Action: CursorRight, Help: "move"},
	{In: typing, Keys: []string{"home", "ctrl+b"}, Action: CursorStart, Help: "move"},
	{In: typing, Keys: []string{"end", "ctrl+e"}, Action: CursorEnd, Help: "move"},
	{In: []Context{Replacing}, Keys: []string{"y"}, Action: ReplaceFile, Help: "replace", Hint: true},
	{In: []Context{Replacing}, Keys: []string{"n", "esc", "ctrl+c"}, Action: KeepFile, Help: "another name", Hint: true},
	{In: []Context{Stopped}, Keys: []string{"enter"}, Action: RestartEditor, Help: "restart", Hint: true},
	{In: []Context{Stopped, Stuck}, Keys: []string{"ctrl+q"}, Action: Quit, Help: "quit", Hint: true},

	{In: []Context{Grid, Looking, Referring, Leading, Detail}, Keys: []string{"enter"}, Action: OpenRecord, Help: "whole row", Hint: true},
	{In: []Context{Linked}, Keys: []string{"enter"}, Action: Follow, Help: "go there", Hint: true},
	{In: []Context{Referring, Leading}, Keys: []string{"g d"}, Action: JumpToRow, Help: "go to its row", Hint: true},
	{In: []Context{Grid, Looking, Record}, Keys: []string{"g d"}, Action: JumpToRow, Help: "go to its row"},
	{In: []Context{History, Saved}, Keys: []string{"enter"}, Action: PutStatement, Help: "put in query", Hint: true},
	{In: []Context{History, Saved}, Keys: []string{"f"}, Action: OpenFilter, Help: "filter", Hint: true},
	{In: []Context{History}, Keys: []string{"P"}, Action: PutBlock, Help: "put its block", Hint: true},
	{In: []Context{History, Saved}, Keys: []string{"s"}, Action: SaveEntry, Help: "save as", Hint: true},
	{In: []Context{Saved}, Keys: []string{"D"}, Action: DeleteQuery, Help: "delete", Hint: true},
	{In: []Context{Overview}, Keys: []string{"enter"}, Action: OpenStatement, Help: "its result", Hint: true},
	{In: []Context{Record}, Keys: []string{"esc", "q", "ctrl+o"}, Action: Back, Help: "back", Hint: true},
	{In: []Context{Record}, Keys: []string{"h", "left"}, Action: PreviousRow, Help: "other rows", Hint: true},
	{In: []Context{Record}, Keys: []string{"l", "right"}, Action: NextRow, Help: "other rows", Hint: true},
	{In: tables, Keys: []string{"h", "left"}, Action: PreviousColumn, Help: "left, right"},
	{In: tables, Keys: []string{"l", "right"}, Action: NextColumn, Help: "left, right"},
	{In: tables, Keys: []string{"0", "^"}, Action: FirstColumn, Help: "first, last"},
	{In: tables, Keys: []string{"$"}, Action: LastColumn, Help: "first, last"},
	{In: rows, Keys: []string{"y c"}, Action: CopyValue, Help: "copy value", Hint: true},
	{In: rows, Keys: []string{"y j"}, Action: CopyJSON, Help: "copy as JSON"},
	{In: rows, Keys: []string{"y v"}, Action: CopyCSV, Help: "copy as CSV"},
	{In: rows, Keys: []string{"y m"}, Action: CopyMarkdown, Help: "copy as Markdown"},
	{In: rows, Keys: []string{"y J"}, Action: CopyAllJSON, Help: "copy all rows"},
	{In: rows, Keys: []string{"y V"}, Action: CopyAllCSV, Help: "copy all rows"},
	{In: rows, Keys: []string{"y M"}, Action: CopyAllMarkdown, Help: "copy all rows"},
	{In: rows, Keys: []string{"e j"}, Action: ExportJSON, Help: "export JSON, CSV", Hint: true},
	{In: rows, Keys: []string{"e v"}, Action: ExportCSV, Help: "export JSON, CSV"},
	{In: lists, Keys: []string{"j", "down", "ctrl+n"}, Action: SelectNext, Help: "down, up"},
	{In: lists, Keys: []string{"k", "up", "ctrl+p"}, Action: SelectPrevious, Help: "down, up"},
	{In: lists, Keys: []string{"g g", "home"}, Action: SelectFirst, Help: "first"},
	{In: lists, Keys: []string{"G", "end"}, Action: SelectLast, Help: "last"},
	{In: lists, Keys: []string{"/"}, Action: OpenSearch, Help: "search"},
	{In: lists, Keys: []string{"?"}, Action: OpenSearchUp, Help: "search"},
	{In: lists, Keys: []string{"n"}, Action: FindNext, Help: "matches"},
	{In: lists, Keys: []string{"N"}, Action: FindPrevious, Help: "matches"},
	{In: lists, Keys: []string{"ctrl+d"}, Action: SelectPageDown, Help: "half page"},
	{In: lists, Keys: []string{"ctrl+u"}, Action: SelectPageUp, Help: "half page"},

	{In: moving, Keys: []string{"ctrl+w h", "ctrl+w ctrl+h", "ctrl+w left"}, Action: FocusLeft, Help: "move"},
	{In: moving, Keys: []string{"ctrl+w j", "ctrl+w ctrl+j", "ctrl+w down"}, Action: FocusDown, Help: "move"},
	{In: moving, Keys: []string{"ctrl+w k", "ctrl+w ctrl+k", "ctrl+w up"}, Action: FocusUp, Help: "move"},
	{In: moving, Keys: []string{"ctrl+w l", "ctrl+w ctrl+l", "ctrl+w right"}, Action: FocusRight, Help: "move"},
	{In: moving, Keys: []string{"ctrl+w p", "ctrl+w ctrl+p"}, Action: FocusPrevious, Help: "back"},
	{In: panels, Keys: []string{"ctrl+w o", "ctrl+w ctrl+o"}, Action: ToggleZoom, Help: "zoom"},
	{In: panels, Keys: []string{"ctrl+w q"}, Action: HidePane, Help: "hide"},
	{In: moving, Keys: []string{"ctrl+w ?"}, Action: ShowKeys, Help: "all keys"},
	{In: panels, Keys: []string{":"}, Action: OpenCommandLine, Help: "command line"},
	{In: append([]Context{Prompt}, panels...), Keys: []string{"ctrl+q"}, Action: Quit, Help: "quit"},
}

// Match is the result of adding one key to the keys already typed. At most one
// field is set; both are empty when the keys are not bound to anything.
type Match struct {
	Action  Action
	Pending string // an unfinished sequence, waiting for its next key
}

// Resolve looks up pending followed by key.
func Resolve(bindings []Binding, in Context, pending, key string) Match {
	typed := strings.TrimPrefix(pending+" "+key, " ")
	unfinished := false
	for _, binding := range bindings {
		if !binding.appliesIn(in) || slices.Contains(binding.Inside, in) {
			continue
		}
		if slices.Contains(binding.Keys, typed) {
			return Match{Action: binding.Action}
		}
		unfinished = unfinished || slices.ContainsFunc(binding.Keys, func(keys string) bool {
			return strings.HasPrefix(keys, typed+" ")
		})
	}
	if unfinished {
		return Match{Pending: typed}
	}
	return Match{}
}

// Hints describes the bindings that are worth showing all the time.
func Hints(bindings []Binding, in Context) []Entry {
	var groups []group
	for _, binding := range bindings {
		if !binding.Hint || !binding.appliesIn(in) {
			continue
		}
		if first, name := family(bindings, in, binding.Keys[0]); first != "" {
			groups = add(groups, "", first, name)
			continue
		}
		groups = addBinding(groups, binding)
	}
	return entries(groups, "/")
}

func (b Binding) appliesIn(in Context) bool {
	return slices.Contains(b.In, in)
}
