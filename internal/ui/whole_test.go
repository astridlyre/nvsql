package ui

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/mysql"
	"flat9.dev/nvsql/internal/screen"
	"flat9.dev/nvsql/internal/sqltext"
	"flat9.dev/nvsql/internal/testkit"
	"flat9.dev/nvsql/internal/theme"
)

// world stands in for the shell and all behind it: databases, files, Neovim, the clock and
// a user who presses whatever there is. It carries out effects, answers when it likes, and
// complains about an effect that the real shell could not or must not carry out.
type world struct {
	random *rand.Rand
	state  app.State
	last   app.Event // what the effects are an answer to
	asked  bool      // there was a question before it
	kind   bool      // from now on everything works

	started  bool   // there is a Neovim, or was one
	queries  string // the file it shows
	running  bool   // it runs
	open     map[int]bool
	opening  map[int]bool
	waiting  []pending
	approved map[int]bool // runs the user has said yes to
	exited   bool

	seen     map[string]int // effects, by type
	story    []string
	problems []string
}

// pending is an answer that hasn't come yet.
type pending struct {
	uses       string // what keeps the session busy, or ""
	id         int
	connection int
	good, bad  app.Event
	cancelled  app.Event // nil if it can't be cancelled
	beat       bool      // it comes again and again
}

const (
	hunter = "hunter2" // the password
	files  = "/data"
)

var written = mysql.Adapter{}.Describe().Syntax

var statements = []string{
	"select * from orders", "select id, customer_id from orders", "delete from orders", "update orders set id = 1 where id = 2",
	"select next_id()", "select @n := @n + 1", "begin", "commit", "rollback", "create table x (id int)", "use shop", "call tidy()",
	"alter user me identified by '" + hunter + "'", "select 1;\nselect 2;\ndelete from orders;\nselect 3", "begin; select 1; commit",
	"", ";;", "select '", "selec", "/* only a comment */", "delimiter //\nselect 1//", "select 'x\x1b[2J日本' as `odd\n`",
}

var shop = db.Schema{Current: "shop", Others: "Other databases", Tables: []db.Table{
	{Namespace: "shop", Name: "customers", Columns: []db.Column{{Name: "id", Type: "int"}, {Name: "email", Type: "text"}}},
	{Namespace: "shop", Name: "orders", Columns: []db.Column{{Name: "id", Type: "int"}, {Name: "customer_id", Type: "int"}}, RefersTo: []db.Reference{toCustomers}},
	{Namespace: "shop", Name: "recent", View: true, Columns: []db.Column{{Name: "id", Type: "int"}}},
	{Namespace: "mysql", Name: "user", Columns: []db.Column{{Name: "Host", Type: "char"}}},
}, Objects: []db.Object{{Namespace: "shop", Kind: db.Procedure, Name: "tidy"}, {Namespace: "shop", Kind: db.Event, Name: "nightly"}}}

var (
	customers   = db.Object{Namespace: "shop", Kind: db.BaseTable, Name: "customers"}
	toCustomers = db.Reference{Name: "buyer", Other: customers, From: []string{"customer_id"}, To: []string{"id"}}
)

func newWorld(seed uint64) *world {
	random := rand.New(rand.NewPCG(seed, 5)) //nolint:gosec // only picks what to do
	chance := func() bool { return random.IntN(2) == 0 }
	var profiles []config.Profile
	for _, name := range []string{"work", "staging", "local"} {
		profiles = append(profiles, config.Profile{
			Name: name, Adapter: "mysql", Syntax: written, Password: chance(), CountRows: chance(), History: chance(), AutoReconnect: chance(),
		})
	}
	state := app.New(profiles[:random.IntN(4)]...)
	state.Theme, _ = theme.BuiltIn("light")
	state.ConfigPath, state.PromptForMutations = "/config.toml", chance()
	state.QueryDir, state.HistoryDir, state.SavedDir = files+"/queries", files+"/history", files+"/saved"
	return &world{
		random: random, state: state, open: map[int]bool{}, opening: map[int]bool{}, approved: map[int]bool{}, seen: map[string]int{},
	}
}

func (w *world) complain(format string, values ...any) {
	w.problems = append(w.problems, fmt.Sprintf(format, values...))
}

func pick[T any](w *world, from []T) T { return from[w.random.IntN(len(from))] }

// happens feeds an event to the app and carries out what it wants.
func (w *world) happens(event app.Event) {
	before := w.state
	w.story = append(w.story, fmt.Sprintf("%.150q in %s", fmt.Sprintf("%T%+v", event, event), app.KeyContext(before)))
	w.last, w.asked = event, app.Asking(before)
	state, effects := app.Update(before, event)
	if w.random.IntN(20) == 0 { // the same again must give the same, or something was changed in place
		if again, twice := app.Update(before, event); !reflect.DeepEqual(again, state) || !reflect.DeepEqual(twice, effects) {
			w.complain("a second time it gives something else")
		}
	}
	w.state = state
	if key, ok := event.(app.KeyPressed); ok && w.asked && key.Key == "y" {
		w.approved[state.Run.ID] = true // of several statements, the first one stands for all
	}
	for _, effect := range effects {
		if w.exited {
			w.complain("%T after the end", effect)
		}
		w.perform(effect)
	}
	if w.random.IntN(8) == 0 { // drawing takes far longer than all the rest
		w.look()
	}
}

// look checks what the user sees.
func (w *world) look() {
	drawn := Render(w.state)
	if strings.Contains(drawn, hunter) && w.state.Connection.Status == app.AskingPassword {
		w.complain("the password is on the screen")
	}
	if w.state.Width < 1 || w.state.Height < 1 {
		return
	}
	lines := strings.Split(drawn, "\n")
	if len(lines) != w.state.Height {
		w.complain("%d lines on a screen of %d", len(lines), w.state.Height)
	}
	for _, line := range lines {
		if width := ansi.StringWidth(line); width > w.state.Width {
			w.complain("%d cells on a screen of %d: %q", width, w.state.Width, ansi.Strip(line))
		}
	}
	if at, _, ok := Cursor(w.state); ok && (at.X < 0 || at.Y < 0 || at.X >= w.state.Width || at.Y >= w.state.Height) {
		w.complain("the cursor is at %+v", at)
	}
}

func (w *world) await(p pending) { w.waiting = append(w.waiting, p) }

// occupies checks that a session is there, and that nothing else is using it.
func (w *world) occupies(effect app.Effect, connection int) {
	if !w.open[connection] {
		w.complain("%T without a connection", effect)
	}
	for _, p := range w.waiting {
		if p.uses != "" && p.connection == connection {
			w.complain("%T during a %s", effect, p.uses)
		}
	}
}

func (w *world) needsEditor(effect app.Effect) {
	if !w.started {
		w.complain("%T before there is a Neovim", effect)
	}
}

func (w *world) cancel(what string, id int) {
	for i, p := range w.waiting {
		if p.uses == what && p.id == id {
			w.waiting[i].good, w.waiting[i].bad = p.cancelled, p.cancelled
		}
	}
}

func (w *world) perform(effect app.Effect) {
	w.seen[strings.TrimPrefix(fmt.Sprintf("%T", effect), "app.")]++
	switch effect := effect.(type) {
	case app.Exit:
		w.exited = true
	case app.StartEditor:
		if w.running {
			w.complain("a second Neovim")
		}
		w.started, w.running = true, true
	case app.SendKeys:
		w.needsEditor(effect)
		if strings.HasSuffix(effect.Keys, "qa<CR>") && w.running { // Neovim may refuse
			w.await(pending{good: app.EditorExited{}, bad: app.EditorAnswered{}})
		}
	case app.ResizeEditor, app.PasteText, app.PutText, app.NoteOutcome, app.MarkMistake, app.ShowDefinition, app.OfferCompletions, app.OfferDescription:
		w.needsEditor(effect)
	case app.OpenQueries:
		w.needsEditor(effect)
		w.queries = effect.Path
	case app.FindPassword:
		w.await(pending{id: effect.ID, good: app.PasswordFound{ID: effect.ID, Password: db.NewSecret(hunter)}, bad: app.PasswordMissing{ID: effect.ID, Problem: pick(w, []string{"", "no keyring"})}})
	case app.OpenConnection:
		if len(w.open)+len(w.opening) > 0 {
			w.complain("a second connection: open %v, opening %v", w.open, w.opening)
		}
		w.opening[effect.ID] = true
		w.await(pending{
			id: effect.ID, connection: effect.ID, good: app.ConnectionOpened{ID: effect.ID, Unverified: w.random.IntN(2) == 0},
			bad: app.ConnectionRefused{ID: effect.ID, Problem: "refused", PasswordRejected: w.random.IntN(2) == 0, PasswordExposed: w.random.IntN(4) == 0},
		})
	case app.CloseConnection:
		delete(w.open, effect.ID)
		delete(w.opening, effect.ID)
		for i, p := range w.waiting { // the shell stops its jobs, and their answers still come
			if p.connection == effect.ID && p.cancelled != nil {
				w.waiting[i].good, w.waiting[i].bad, w.waiting[i].uses = p.cancelled, p.cancelled, ""
			}
		}
	case app.CheckConnection:
		if !w.open[effect.ID] {
			return // as in the shell
		}
		w.await(pending{
			id: effect.ID, connection: effect.ID, good: app.ConnectionChecked{ID: effect.ID, Runs: effect.Runs, Transaction: w.transaction()},
			bad: app.ConnectionChecked{ID: effect.ID, Runs: effect.Runs, Problem: "gone"},
		})
	case app.Later:
		_, beat := effect.Event.(app.CheckDue)
		w.await(pending{good: effect.Event, bad: effect.Event, beat: beat})
	case app.Tick:
		tick := app.Ticked{Export: w.state.Exporting.ID, Rows: w.random.IntN(9)}
		w.await(pending{good: tick, bad: tick, beat: true})
	case app.LoadSchema:
		w.await(pending{connection: effect.Connection, good: app.SchemaLoaded{Connection: effect.Connection, Schema: pick(w, []db.Schema{shop, shop, {}})}, bad: app.SchemaFailed{Connection: effect.Connection, Problem: "no"}})
	case app.Inspect:
		answer := app.Inspected{ID: effect.ID, Text: "create table orders (id int)"}
		answer.About = db.About{RefersTo: []db.Reference{toCustomers}, Indexes: []db.Index{{Name: "primary", Columns: []string{"id"}}}}
		w.await(pending{id: effect.ID, good: answer, bad: app.InspectionFailed{ID: effect.ID, Problem: "no"}})
	case app.Remember:
		if text, err := json.Marshal(effect); err != nil || strings.Contains(string(text), hunter) {
			w.complain("the password goes to disk: %s, %v", text, err)
		}
		w.await(pending{good: app.Ticked{}, bad: app.NotRemembered{Problem: "disk full"}})
	case app.LoadHistory:
		entries := []app.Entry{{Statement: "select 1", Outcome: "1 row"}, {LeftOut: "may contain a password"}, {Statement: "delete from orders", Batch: "a"}, {Statement: "commit", Batch: "a"}}
		w.await(pending{id: effect.ID, good: app.HistoryLoaded{ID: effect.ID, Now: time.Unix(1e9, 0), Entries: entries[:w.random.IntN(5)]}, bad: app.HistoryLoaded{ID: effect.ID, Problem: "no"}})
	case app.LoadRecent:
		loaded := app.RecentLoaded{Connection: effect.Connection, Entries: []app.Entry{{Statement: "select * from orders"}}}
		w.await(pending{good: loaded, bad: app.RecentLoaded{Connection: effect.Connection}})
	case app.LoadQueries:
		queries := []app.SavedQuery{{Name: "top customers", Text: "select 1"}, {Name: "broken", Problem: "too big"}, {Name: "日本", Text: "select 2;\nselect 3"}}
		w.await(pending{id: effect.ID, good: app.QueriesLoaded{ID: effect.ID, Now: time.Unix(1e9, 0), Queries: queries[:w.random.IntN(4)]}, bad: app.QueriesLoaded{ID: effect.ID, Problem: "no"}})
	case app.SaveQuery:
		if !strings.HasPrefix(effect.Path, files+"/saved/") {
			w.complain("saves to %s", effect.Path)
		}
		w.await(pending{good: app.QuerySaved{Name: effect.Name}, bad: app.QuerySaved{Name: effect.Name, Problem: "disk full"}})
	case app.DeleteQuery:
		if !w.asked || !strings.HasPrefix(effect.Path, files+"/saved/") {
			w.complain("deletes %s without asking", effect.Path)
		}
		w.await(pending{good: app.QueryDeleted{Name: effect.Name}, bad: app.QueryDeleted{Name: effect.Name, Problem: "no"}})
	case app.RunQuery:
		w.occupies(effect, effect.Connection)
		if sqltext.Changes(effect.Statement, written) && (effect.Guarded || w.state.PromptForMutations && !w.approved[effect.ID] && !w.inApprovedBatch(effect)) {
			w.complain("%q runs without a yes", effect.Statement)
		}
		w.await(pending{
			uses: "query", id: effect.ID, connection: effect.Connection, good: app.QueryFinished{ID: effect.ID, Result: w.result(), Took: time.Millisecond, Transaction: w.transaction()},
			bad: app.QueryFailed{
				ID: effect.ID, Problem: "no such\nthing", Transaction: w.transaction(), Undone: w.random.IntN(4) == 0, ConnectionLost: w.random.IntN(4) == 0,
				Mistake: sqltext.Mistake{Found: w.random.IntN(2) == 0, At: w.random.IntN(40), Message: "syntax error"},
			}, cancelled: app.QueryFailed{ID: effect.ID, Problem: "cancelled", Cancelled: true, Transaction: w.transaction()},
		})
	case app.CancelQuery:
		w.cancel("query", effect.ID)
	case app.Explain:
		w.occupies(effect, effect.Connection)
		if effect.Measure && sqltext.Against(sqltext.Measuring, effect.Statement, written) != (sqltext.Objection{}) {
			w.complain("measures %q", effect.Statement)
		}
		number := db.Value{Kind: db.Number, Text: "1000000"}
		w.await(pending{
			uses: "plan", id: effect.ID, connection: effect.Connection, good: app.Explained{ID: effect.ID, Steps: []db.Step{{Text: "Sort", Does: []db.Work{db.Sorts}, Rows: number}, {Depth: 1, Text: "Scan orders", Does: []db.Work{db.ReadsTable}, Rows: number, Cost: number}}},
			bad:       app.ExplainFailed{ID: effect.ID, Problem: "no", ConnectionLost: w.random.IntN(4) == 0},
			cancelled: app.ExplainFailed{ID: effect.ID, Cancelled: true},
		})
	case app.CancelExplain:
		w.cancel("plan", effect.ID)
	case app.Trace:
		w.occupies(effect, effect.Connection)
		w.repeats(effect, effect.Statement)
		origins := make([]db.Origin, effect.Columns)
		for i := range origins {
			origins[i] = db.Origin{Namespace: "shop", Table: "orders", Column: pick(w, []string{"id", "customer_id"}), Source: "o"}
		}
		w.await(pending{uses: "trace", id: effect.ID, connection: effect.Connection, good: app.Traced{ID: effect.ID, Origins: origins}, bad: app.TraceFailed{ID: effect.ID, Problem: "no", ConnectionLost: w.random.IntN(4) == 0}, cancelled: app.TraceFailed{ID: effect.ID, Cancelled: true}})
	case app.CancelTrace:
		w.cancel("trace", effect.ID)
	case app.CountRows: // gives way by itself, and says nothing if it fails
		w.occupies(effect, effect.Connection)
		w.repeats(effect, effect.Statement)
		w.await(pending{good: app.RowsCounted{Run: effect.Run, Rows: 5000}, bad: app.Ticked{}})
	case app.ListFolders:
		w.await(pending{good: app.FoldersListed{ID: effect.ID, Names: []string{"日本", "docs"}}, bad: app.FoldersListed{ID: effect.ID, Problem: "no"}})
	case app.CheckFile:
		w.await(pending{good: app.FileChecked{ID: effect.ID, Exists: w.random.IntN(2) == 0}, bad: app.FileChecked{ID: effect.ID, Problem: "no folder"}})
	case app.Export:
		uses := ""
		if effect.Statement != "" {
			uses = "export"
			w.occupies(effect, effect.Connection)
			w.repeats(effect, effect.Statement)
		}
		w.await(pending{uses: uses, id: effect.ID, connection: effect.Connection, good: app.ExportFinished{ID: effect.ID, Rows: 9, Path: effect.Path}, bad: app.ExportFailed{ID: effect.ID, Problem: "disk full", ConnectionLost: uses != "" && w.random.IntN(4) == 0}, cancelled: app.ExportFailed{ID: effect.ID, Cancelled: true}})
	case app.CancelExport:
		w.cancel("export", effect.ID)
		w.cancel("", effect.ID)
	case app.Copy:
		w.await(pending{good: app.Copied{What: effect.What, Rest: effect.Rest, Unsure: w.random.IntN(2) == 0}, bad: app.CopyFailed{Problem: "no clipboard"}})
	}
}

func (w *world) inApprovedBatch(effect app.RunQuery) bool {
	runs := w.state.Batch.Runs
	at := slices.IndexFunc(runs, func(r app.Run) bool { return r.ID == effect.ID && r.Statement == effect.Statement })
	return at > 0 && w.approved[runs[0].ID]
}

func (w *world) repeats(effect app.Effect, statement string) {
	if !sqltext.Repeatable(statement, written) {
		w.complain("%T runs %q again", effect, statement)
	}
}

func (w *world) transaction() db.Transaction {
	return pick(w, []db.Transaction{db.UnknownTransaction, db.NoTransaction, db.NoTransaction, db.OpenTransaction, db.FailedTransaction})
}

func (w *world) result() db.Result {
	result := db.Result{Affected: int64(w.random.IntN(3)) - 1, Others: w.random.IntN(2)}
	if w.random.IntN(4) == 0 {
		return result
	}
	result.Columns, result.Truncated = []string{"id", "customer_id", "日本"}[:1+w.random.IntN(3)], w.random.IntN(2) == 0
	for range w.random.IntN(40) {
		row := make([]db.Value, len(result.Columns))
		for i := range row {
			row[i] = pick(w, []db.Value{{Kind: db.Null}, {Kind: db.Number, Text: "7"}, {Kind: db.Text, Text: `{"a": [1, "日本"]}`}, {Kind: db.Text, Text: "a\n\x1b[31mb\t"}, {Kind: db.Binary, Text: "\x00\xff"}})
		}
		result.Rows = append(result.Rows, row)
	}
	return result
}

// answer lets one of the waiting answers come.
func (w *world) answer(i int) {
	p := w.waiting[i]
	w.waiting = slices.Delete(w.waiting, i, i+1)
	event := p.good
	if !w.kind && w.random.IntN(6) == 0 {
		event = p.bad
	}
	if e, ok := event.(app.ConnectionOpened); ok { // also if nobody waits for it: then it has to be closed
		delete(w.opening, e.ID)
		w.open[e.ID] = true
	}
	if e, ok := event.(app.ConnectionRefused); ok {
		delete(w.opening, e.ID)
	}
	if _, ok := event.(app.EditorExited); ok {
		if !w.running {
			return
		}
		w.running = false
	}
	w.happens(event)
}

// presses types a key. Mostly it is one that means something now.
func (w *world) presses() {
	bindings := app.Bindings(w.state)
	if context := app.KeyContext(w.state); w.random.IntN(4) > 0 {
		bindings = slices.DeleteFunc(slices.Clone(bindings), func(b keymap.Binding) bool { return !slices.Contains(b.In, context) || len(b.Inside) > 0 })
	}
	// These end a round early, or what it was about. There are other rounds for that.
	rare := []keymap.Action{keymap.Quit, keymap.HidePane, keymap.Disconnect}
	if w.random.IntN(8) > 0 {
		bindings = slices.DeleteFunc(slices.Clone(bindings), func(b keymap.Binding) bool { return slices.Contains(rare, b.Action) })
	}
	if len(bindings) == 0 || w.random.IntN(6) == 0 {
		w.key(pick(w, strings.Fields("a y n / . 日 x 1 enter esc tab backspace space ctrl+c ctrl+w up down G shift+tab f12")))
		return
	}
	for _, key := range strings.Fields(pick(w, pick(w, bindings).Keys)) {
		w.key(key)
	}
}

func (w *world) key(key string) {
	text := ""
	if len([]rune(key)) == 1 {
		text = key
	}
	if !w.exited {
		w.happens(app.KeyPressed{Key: key, Text: text})
	}
}

// edits is what may come from Neovim.
func (w *world) edits() {
	statement := pick(w, statements)
	file := w.queries
	if w.random.IntN(8) == 0 {
		file = pick(w, []string{"", files + "/queries/work.sql", files + "/queries/staging.sql"})
	}
	cursor := w.random.IntN(len(statement) + 1)
	if w.random.IntN(2) == 0 {
		w.happens(app.QueryRequested{Text: statement, Cursor: cursor, Selected: w.random.IntN(2) == 0, For: app.ToRun, Place: app.Place{Buffer: 1, At: 3}, Queries: file})
		return
	}
	w.happens(pick(w, []app.Event{
		app.QueryRequested{Text: statement, Cursor: cursor, Selected: w.random.IntN(2) == 0, For: app.ToRun, Place: app.Place{Buffer: 1, At: 3}, Queries: file},
		app.QueryRequested{Text: statement, Cursor: cursor, For: app.ToRun, Queries: file},
		app.QueryRequested{Text: statement, Cursor: cursor, For: pick(w, []app.Purpose{app.ToExplain, app.ToMeasure}), Place: app.Place{Buffer: 1}, Queries: file},
		app.SaveRequested{Text: statement, Cursor: cursor, Selected: w.random.IntN(2) == 0, Name: pick(w, []string{"", "top", "../../x", "a/b"}), Queries: file},
		app.CompletionRequested{ID: w.random.IntN(99), Text: statement, Cursor: cursor},
		app.DescriptionRequested{ID: w.random.IntN(99), Text: statement, Cursor: cursor},
		app.ListRequested{List: pick(w, []app.List{app.PastRuns, app.SavedQueries})},
		app.EditorSplitsChanged{Directions: []string{"h", "j", "k", "l"}[w.random.IntN(5):]},
		app.EditorColorsChanged{Palette: w.random.IntN(2) == 0},
		app.EditorReading{Reading: w.random.IntN(2) == 0}, app.DefinitionClosed{}, app.EditorSilent{}, app.EditorAnswered{},
		app.EditorRedrew{Changes: []screen.Change{screen.Resize{Width: 1 + w.random.IntN(90), Height: 1 + w.random.IntN(40)}, screen.Draw{Cells: []screen.Cell{{Text: "日"}, {}, {Text: "x"}}}}},
	}))
}

// habits are what people do, as single keys rarely lead far. Anything can come in between.
var habits = []string{
	"ctrl+w j e j o u t enter enter y", "ctrl+w j e v ctrl+w x enter", "ctrl+w j g d", "ctrl+w j g d ctrl+c", "ctrl+w j e j o enter ctrl+c", "ctrl+w j l g d g d esc", "ctrl+w j y V", "ctrl+w j enter j l esc",
	"ctrl+w j / a enter n N", "ctrl+w h j j p", "ctrl+w h j i j", "ctrl+w h j j I j enter esc", "ctrl+w h j s q", "ctrl+w h / o r d enter p",
	"ctrl+w h g s s a b enter y", "ctrl+w h g s D y", "ctrl+w h g l j enter", "ctrl+w h g l f o r enter P", "f o r enter", "j s t o p enter y", "j D y", "j D n", "enter", "j j P", "ctrl+c", "esc",
}

func (w *world) habit() {
	for _, key := range strings.Fields(pick(w, habits)) {
		w.key(key)
		quick := slices.IndexFunc(w.waiting, func(p pending) bool { return !p.beat })
		switch n := w.random.IntN(8); {
		case w.exited:
			return
		case n < 5 && quick >= 0:
			w.answer(quick)
		case n < 6:
			w.step()
		}
	}
}

// step lives through something, whatever comes next.
func (w *world) step() {
	if w.exited {
		return
	}
	switch n := w.random.IntN(100); {
	case n < 12:
		w.habit()
	case n < 50:
		w.presses()
	case n < 82 && len(w.waiting) > 0:
		if i := w.random.IntN(len(w.waiting)); !w.waiting[i].beat || w.random.IntN(3) == 0 {
			w.answer(i)
		}
	case n < 93 && w.running:
		w.edits()
	case n < 94 && w.running && w.random.IntN(8) == 0:
		w.running = false
		w.happens(app.EditorExited{Problem: pick(w, []string{"", "signal: killed"})})
	case n < 95 && w.random.IntN(3) == 0:
		w.happens(app.Resized{Width: w.random.IntN(140), Height: w.random.IntN(45)})
	case n < 97:
		w.happens(app.Pasted{Text: pick(w, []string{"x", "a\nb", "日本\x1b[2J", ""})})
	case n < 98:
		w.happens(app.SetupReady{ID: w.state.Connection.ID - w.random.IntN(2)})
	case n < 99 && w.random.IntN(8) == 0:
		w.happens(app.SetupEnded{ID: w.state.Connection.ID - w.random.IntN(2)})
	}
}

// settle lets all answers come, and all is well from here on.
func (w *world) settle() {
	w.kind = true
	for range 300 {
		i := slices.IndexFunc(w.waiting, func(p pending) bool { return !p.beat })
		if w.exited {
			return
		}
		if i < 0 {
			for id := range w.open {
				if id != w.state.Connection.ID {
					w.complain("connection %d stays open, and nobody uses it", id)
				}
			}
			return
		}
		w.answer(i)
	}
	w.complain("it never settles: %d answers to go", len(w.waiting))
}

// TestTheWholeApp does random things and checks that some rules always hold. Each
// kind of effect has to come up, or the rules about it prove nothing.
func TestTheWholeApp(t *testing.T) {
	seen := map[string]int{}
	for seed := range testkit.Seeds(t, 200) {
		w := newWorld(seed)
		check := func() {
			if len(w.problems) > 0 {
				t.Fatalf("seed %d: %s\nafter\n%s", seed, strings.Join(w.problems, "\n"), strings.Join(w.story[max(len(w.story)-25, 0):], "\n"))
			}
		}
		w.happens(app.Resized{Width: 40 + w.random.IntN(100), Height: 10 + w.random.IntN(35)})
		if len(w.state.Profiles) > 0 && w.random.IntN(5) > 0 { // most of it needs a connection
			w.key("enter")
			w.settle()
			w.kind = false
		}
		for range 150 {
			if check(); w.exited {
				break
			}
			w.step()
		}
		w.settle()
		w.look()
		check()
		if !w.exited && len(w.state.Waits) > 0 {
			t.Fatalf("seed %d: still loading %v, and nothing will come\nafter\n%s", seed, w.state.Waits, strings.Join(w.story[max(len(w.story)-40, 0):], "\n"))
		}
		w.leaves()
		check()
		if !w.exited {
			t.Fatalf("seed %d: no way out of %s\nafter\n%s", seed, app.KeyContext(w.state), strings.Join(w.story[max(len(w.story)-40, 0):], "\n"))
		}
		for effect, times := range w.seen {
			seen[effect] += times
		}
	}
	if t.Failed() || testkit.Repeating() {
		return
	}
	for _, effect := range effectTypes(t) {
		if seen[effect] == 0 {
			t.Errorf("%s never came up", effect)
		}
	}
	t.Log(seen)
}

// leaves tries what a user would, who wants to go and has no idea where they are.
func (w *world) leaves() {
	w.happens(app.Resized{Width: 100, Height: 30})
	w.happens(app.EditorSplitsChanged{}) // whoever goes on to the left gets to the last split
	for _, key := range strings.Fields("esc esc esc esc ctrl+w h ctrl+q y") {
		if app.Asking(w.state) && key != "y" {
			w.key("n")
		}
		w.key(key)
		w.settle() // Neovim goes when it is told to
	}
}

func effectTypes(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "../app/effect.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, declared := range file.Decls {
		if f, ok := declared.(*ast.FuncDecl); ok && f.Name.Name == "isEffect" {
			types = append(types, f.Recv.List[0].Type.(*ast.Ident).Name)
		}
	}
	if len(types) < 30 {
		t.Fatalf("only %d effects: %v", len(types), types)
	}
	return types
}
