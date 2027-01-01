# nvsql

A vim-centred TUI for working with databases: run queries, explore schemas, benchmark and optimise. It embeds Neovim as the query editor. MySQL 8+ comes first, then SQLite, then PostgreSQL.

## How we work
We build in small steps. Each step ends with an app that runs.

1. Agree what the step covers.
2. Take it through the four phases below.
3. Stage the changes and stop. Summarise what changed, what the review found and what to try by hand.
4. The user reviews and tries it. Commit only after they approve.
5. Use what we learned to adjust the next step.

Claude currently writes the code. If the user asks to go back to guiding, explain, set a small task with a check, and review their code instead. The user likes Clojure and data-oriented design, so comparisons with Clojure or re-frame are welcome.

## Methodology
Every feature goes through these phases, in order.

### 1. Scaffold
Create the files, types and function signatures the feature needs, with stub bodies. The project must compile. Deciding the shape of the data is the main work here.

### 2. Test
Ask: **how do I prove this works correctly?** Write a suite that fails unless the feature works as expected. Run it against the stubs and check that each new test fails for the right reason. If a test passes against a stub, either it proves nothing or it guards existing behaviour; know which.

### 3. Implement
Write the feature until the suite passes. If a test turns out to be wrong, say so and fix it openly; never weaken one just to get a pass.

### 4. Review
Read the new code again and ask:
- Do the tests exercise the feature in a non-trivial way? Break the code on purpose and check that a test notices.
- Do the tests make hidden assumptions that need confirming, such as terminal behaviour, library behaviour or timing? Confirm them against the real thing.
- How would a user break this? Assume they will try: closing, splitting and renaming things in Neovim, resizing, switching away before an answer arrives, doing it all in the wrong order. After anything they do, there must be a way back to their work. Prefer a test that does random things and checks a rule, such as `TestNothingBreaksTheQueries` and `TestTreeHoldsTogether`, to a list of cases we thought of.
- How well does the code fit data-oriented design? Could a branch be a table?
- Is mutation local to a function? Is every function pure, apart from the thin I/O shell?

Fix what the review finds, then run `just test` and `just lint` and try the real app.

## Architecture: functional core, thin I/O shell

    input ─▶ Event ─▶ app.Update(State, Event) ─▶ State ─▶ ui.Render ─▶ screen
                             │
                             ▼
                        []Effect (data) ─▶ shell runs it ─▶ Event

- **State** is one plain value. **Events** say what happened (a key was pressed). **Actions** say what the user meant (focus left); the keymap turns keys into actions. **Effects** say what the shell should do.
- `app.Update` is pure. It returns effects as structs, never functions, so tests can compare them.
- Only the shell touches the terminal, network, processes, files, clock, environment or keyring. It makes no decisions.
- There is one way out. A signal is a `Terminated` event, so Bubble Tea's own signal handler is off, and `shell.leave` ends everything, what can get lost first. A terminal that has stopped reading blocks Bubble Tea for good, so `follow` gives up on it after `leavePatience`; If Bubble Tea ends by itself, `leave` plays `Terminated`.
- Pure packages never import shell packages. `depguard` in `.golangci.yml` enforces this: add each new pure package to its file list.

### Packages
| Package | Kind | Role |
|---|---|---|
| `cmd/nvsql` | shell | Wiring only |
| `internal/tui` | shell | Turns Bubble Tea messages into events, runs effects |
| `internal/nvim` | shell | Runs Neovim and talks to it over RPC |
| `internal/mysql` | shell | Database adapter for MySQL |
| `internal/postgres` | shell | Database adapter for PostgreSQL |
| `internal/setup` | shell | Runs the command that makes a database reachable |
| `internal/sqlite` | shell | Database adapter for SQLite; thin for now |
| `internal/secure` | shell | Decides how a connection over the network is protected, for all adapters |
| `internal/keyring` | shell | Stores passwords in the OS keyring |
| `internal/clipboard` | shell | Puts text on the desktop's clipboard |
| `internal/files` | shell | Lists folders, writes files that are complete or not there |
| `internal/history` | shell | Keeps what ran in files |
| `internal/logfile` | shell | Opens the log file |
| `internal/app` | pure | State, events, effects, `Update`, pane layout |
| `internal/cli` | pure | Options table, argument parsing, usage text |
| `internal/complete` | pure | Works out which names fit at the cursor, and describes them |
| `internal/config` | pure | Parses and checks the config file |
| `internal/db` | pure | What we need from any database; `dbtest` is the contract suite |
| `internal/sqltext` | pure | Splits SQL into tokens, finds the statement under the cursor |
| `internal/grid` | pure | Measures, scrolls and cleans tables of values |
| `internal/export` | pure | Writes rows, and files of them, as JSON and CSV |
| `internal/theme` | pure | Parses the theme, holds the built-in ones; its table of roles colours the panes and Neovim |
| `internal/keymap` | pure | Key bindings table, key sequences, hints |
| `internal/manual` | pure | Writes the manual page from the tables of options, commands and keys |
| `internal/match` | pure | Finds and ranks texts by a few letters of them |
| `internal/screen` | pure | Turns Neovim redraw events into a grid of cells |
| `internal/vimkey` | pure | Translates key names to Neovim notation |
| `internal/ui` | pure | Renders state to text, places the cursor |
| `internal/testkit` | tests | Seeds for random tests, a full disk |

Create a package only when a test needs it.

### Neovim
- Effects start in order, directly from Bubble Tea's `Update`. Never send input through a `tea.Cmd`: those run concurrently and would scramble the keys.
- Never wait for Neovim to answer on the UI goroutine. At a "Press ENTER" prompt it answers nothing but key presses.
- Neovim has a session of its own, or a closing window would end it before it can save. `Close` calls `keep`, which saves what is there, and what can't be saved as a copy. If nvsql is killed, `UILeave` does it: by `VimLeavePre` the text is gone. But Neovim skips `UILeave` if that happens inside another autocommand. A signal to Neovim itself leaves no time at all. Hence the save every second: that is all we promise after a `kill -9`.
- Every key makes `watch` ask whether Neovim answers. One that waits for the user does, one that is stuck doesn't (`Editor.Silent`, context `Stuck`). Then quitting goes without it, and other keys still go there: `ctrl+c` ends a loop.
- Neovim reports its splits, so `app.Update` can decide by itself whether `ctrl+w h` moves inside Neovim or to the next pane.

- A message in Neovim must fit on one line (`warn` in `queries.lua`). After a longer one Neovim waits for Enter and does nothing else.
- `queries.lua` decides what Enter means: only Neovim knows whether it is in the command-line window. It sends the text; `app` picks the statement and runs it.
- `Editor.Close` returns an error if text could be saved nowhere. The screen is gone by then, so `main` prints it.
- Keys overtake other requests. Send a request that later keys depend on with `finish`, not `notify`.

- `setup.lua` runs before Neovim reads any config, so that a config can use `vim.g.nvsql`, `require('nvsql.theme')`, `require('nvsql.syntax')` and `require('nvsql.config')`. These are public, like `vim.g.nvsql_adapter`, which `queries.lua` sets: `docs/neovim.md` promises them.
- Neovim reports each style twice, exact and for a palette. `nvsql_colors` says which one to draw.

### Completion
- `complete.lua` is a language server inside Neovim that only passes messages: text and cursor out, suggestions back. `complete.At` decides everything. It gets half-written SQL, so it must never need a statement to be valid.
- Every request gets an answer, if only an empty one, because Neovim waits for it.
- `Syntax.Phrases` lists which words follow each other, with slots such as `<table>` for names. While a phrase fits, only its words and names are offered. A test gives each phrase to the database's own parser.
- `Syntax.Snippets` are pieces to fill in. A field left empty stays `<like this>`, which no database runs; a test checks that, and that a filled one is SQL. They come first in the menu, so `ctrl+y` accepts them; `maxSnippets` leaves room for the plain names below. `Column.Filled` columns are left out.
- What completion puts in, the database must take for exactly that name: the contract suite tries odd ones. `Syntax.Reserved` has the words that need quotes; without it all `Keywords` do. With `Syntax.SmallNames` capitals need them too, and `item.meant` has what the database makes of a name: use that to look for tables, and `item.parts` for what is replaced. `Order` and `order` can be two tables, so `find` takes the exact one first.
- `innermost` treats a function between dollars like a text of its own, but only after `create` and `do`.
- After `on`, `complete/joins.go` offers whole conditions from `Table.RefersTo`, which `Schema` loads for all tables at once. Only tables of the same `SELECT` count (`statement.joining`), and a key we don't fully know gives nothing: a wrong join returns wrong rows without a word.
- What starts with the typed letters comes first, in the order we suggest it. Below come the names that `match` finds in another way (`loose`), but only names, not keywords, functions, joins or snippets, and none right after a value, where an operator is more likely.
- Neovim drops what doesn't start with the typed letters. So `filter_text` in `complete.lua` gives it those letters instead of the name, except to plugins that rank by themselves.
- Neovim 0.12 forgets to ask again when a letter closes the menu and the next one comes quickly. `ask_again` in `complete.lua` does it then; it can go once we need 0.13. `TestKeysOvertakeAnswers` types at several speeds, with slow answers. Try such changes on both versions, and with too little CPU.
- `State.Recent` has the tables used last (`app/recent.go`): from the history when a connection opens, then from what `remember` keeps. So without a history it stays empty. `complete.RecentFirst` puts them first in the schema, and all else keeps that order.
- `K` is a hover request to the same server; `complete.Describe` answers from the names we have loaded, so it also works while the connection is gone.
- The menu opens by itself, so suggest nothing where no name can follow. The first one is selected for `ctrl+y`, but Enter must stay a new line.
- Names come from `db.Lister`, which is optional and must not wait for a running query. `Schema.Partial` means that there were too many to load them all, and the sidebar says so. They load on connect, on `ctrl+l` in the sidebar, and after the statements in `Syntax.Reshaping`.
- `gq` runs `formatprg` through `nvsql_format`, which changes the text only if the program succeeds. sql-formatter breaks `DELIMITER` without saying so, so such text is refused.
- The built-in config closes brackets and quotes itself, so the text after the cursor often has the other half already. Whoever types that half too must get exactly what they typed; `TestPairsAddNothingToCompleteSQL` checks it with random text.
- Test the menu at a human pace too. While a menu is open Neovim takes other paths than for a burst of keys.

### Theme
- Code asks for a role (`theme.Muted`), never for a colour. A new role is one row in `theme.Roles` plus one in `docs/theme.md`; a test compares them.
- Orange (`Accent`) marks one thing: the connection statements run on. `Selection` marks what the keys act on, only in the focused pane. Give nothing else either colour.
- `paint` lays the tone of a pane (`Panel`, `Query` or `Overlay`) under all that is drawn in it, so drawing code needs no background of its own. `Overlay` means that `q` closes it: `app.Passing` says so, and a test compares that with the keymap.
- The tones are quiet, but `TestTonesAreToldApart` measures that one can see them, and what lies on top.
- No boxes. Panes are separated by their tones and by space, or by one line if a theme has no tones (`divider`), such as `terminal`; `margins` in `app/layout.go` holds that space. The results line up with the SQL above them.
- The status line shows only bindings marked `Hint`. The rest appear after `ctrl+w` and on the page of `ctrl+w ?`, both made from the keymap.
- After changing `config.lua`, copy it to `docs/neovim.md`; a test checks that too.

### Queries
- Not everyone wants to be asked before a `DELETE`, so never run a statement the cursor isn't clearly on. When in doubt, `sqltext.At` returns nothing.
- `sqltext.Changes` decides what asks first. An adapter lists what only reads (`Syntax.Reading`); all else asks, also what we never heard of. While the question is there every key is an answer, and only `y` is a yes.
- While the MySQL driver skips the rest of a result it doesn't look at its context, so only closing the line ends that (`line` in `mysql/connect.go`). Take connections from `aside`, not from the pool, and use `endWith` while connecting.
- One query runs at a time. Cancelling must keep the session, with its transaction and temporary tables; that's why the MySQL adapter sends `KILL QUERY` instead of cancelling the driver's context. A cancel can overtake its statement, and a server that is idle ignores it, so `insist` asks until the statement has stopped. No row reaches a `db.Sink` after a cancel, though the server may still send some.
- An adapter returns a `db.MistakeError` with what the database says about the place of an error: an offset, or a name and its clause. `sqltext.Locate` finds it in the statement; if it isn't sure, only the line gets the message. A mark on the wrong word is worse than none.
- Only the adapter knows whether a failure took the whole transaction with it, so it adds `db.ErrTransactionUndone`. The state of the transaction alone doesn't tell: a failed `create table` in MySQL has committed it.
- A session copes with several calls at once (`queues` in the contract suite), though `app` avoids them (`using`). Overlapping calls cost MySQL's driver the connection, hence `busy`.
- A request says where its text is from (`Place`), and that travels with the statement, also through a question or a reconnect. Neovim marks a mistake (`mark` in `queries.lua`) only if the statement is still there, and takes the mark away once its lines change.
- A request also says which file of queries Neovim had then (`Queries`). It may be late, after the user has chosen another connection, and must not run there (`outdated`). The path stays the same when a lost connection comes back.
- `sqltext.Against` is the only place that decides what nvsql may do with a statement by itself: a new purpose is a new `Task` there, and callers only word the refusal. What nvsql runs again must be `Repeatable`, which also means that it calls no function we don't know. An adapter needs a complete list of the harmless ones (`Syntax.Familiar`), or its results aren't counted; `TestFunctionsAreFamiliar` compares it with the server.
- Where statements end has a referee: `TestStatementsEndWhereSQLiteSays` asks SQLite's own parser. `BEGIN` and `END` can be names, so `names` looks at the word before.
- An `expr` mapping that does its work by itself returns `<Ignore>`. After an empty string Neovim waits for more keys and draws nothing.
- A `db.Value` holds what the database stores, digit for digit. Everything from a database passes through `grid.Clean` or `grid.Text` before it reaches the screen, because it may contain escape sequences.
- `save` always makes a backup (`safely`), whatever the config says: with a full disk Neovim would leave half a file. It never fails silently.
- `protect` keeps query files at 0600. Neovim gives an undo file the permissions of its file, so nothing else is needed. Tests of permissions must set the umask, or they pass by luck.
- `files` in `queries.lua` says whose queries a buffer has. Old ones that can't be saved stay open, but don't run on the new connection.
- Each connection has a file of queries that saves itself. Switching closes the old file in every window, or its statements would run on the new connection; what can't be saved goes to a copy next to it. When the user closes the last buffer, it opens again: a nameless buffer is saved by nobody. Files the user opened are never touched.

### Several statements
- A selection with more than one statement is a `Batch` (`app/batch.go`): one `Run` each, one after the other. The one that runs, or that the user has opened, is also `state.Run`, so everything that works on a result works on each.
- Nothing runs after a failure, a `ctrl+c` or a lost connection, not even if the statement was done by then. There is one question for all of them.
- The overview is a table (`Batch.View`) that `Shown` returns. If only one statement gave rows, those show at once. `start` runs something, `run` also forgets what was there before.
- `note` in `queries.lua` puts the outcome behind each statement, until that changes or something else runs. A failure has its mark instead.
- What belongs to no statement is a blank, a comment or a delimiter, or it would be left out without a word. MySQL runs what is in `/*!50100 … */`, so that is a `Live` token (`Syntax.LiveComment`), never a `Comment`.

### Transactions
- The database says whether one is open (`db.Transactor`, optional), never the SQL we saw: `autocommit = 0`, a deadlock or a `create table` change it without a word. We ask after every query and with every heartbeat. An answer from before the last run is ignored.
- MySQL sends this with every answer, but the driver keeps it in a private field, which `mysql/transaction.go` reads. The contract suite notices if an update of the driver moves it.
- Whatever ends the session on the user's wish goes through `leave`, which asks first, whatever `prompt_for_mutations` is. After `:q` Neovim is gone before we can ask, so a no starts it again.
- The status line shows `◆ in transaction`, in the role `Notice`, or in `Error` that it failed. A failed one counts as open (`InTransaction`), because a savepoint may still save it, so leaving asks too.
- What nvsql runs by itself must never fail the user's transaction. `db.Guarded` wraps what we send through `Run` and `Stream`: looks (`RunQuery.Guarded`) and exports. `Count`, `Explain`, `Measure` and `Trace` see to it by themselves. The contract suite (`sparesTransactions`) breaks and stops all of them at random moments. Never guard what the user wrote.

### History
- `remember` in `app/history.go` compares the states before and after every event. So whatever ends a run is noticed, also switching or quitting, and new ways need no code. What nvsql runs by itself, such as a look into a table, has a `Title` and isn't kept.
- It is the only place where SQL goes to disk without the user writing it there. `sqltext.Secret` decides what is left out, by the words in `Syntax.Secret` (`CommonSecrets` and those of the database; `=word` means the whole word); when in doubt it is left out, and so is the message of its failure.
- A batch keeps its statements together (`Entry.Batch`), also those that never ran. Two nvsqls may write at once, so its entries need not be next to each other in the file.
- `enter` only puts text into the editor (`PutText`). It never runs anything.
- The shell writes in order and in the background, and finishes before nvsql quits.

### Keys
- `keymap.Change` puts the user's keys (`[keys]` in the config) in place of the default ones. Ask `app.Bindings(state)` for the keys, never `keymap.Default`, and `keymap.First` or `keymap.Short` for a key in a message.
- Prompts and questions keep their keys (`asking`), or a letter would be missing from a password; `ctrl+c` always stops something, so messages may name it. `fixed` says why for each.
- A key that is taken, or hides a longer one, is a mistake that keeps nvsql from starting. Nothing is resolved silently.
- The names of the actions are public. Renaming one breaks config files.
- What Neovim acts on (`Inside`) gets its keys from `keymap.ForNeovim` when Neovim starts; `queries.lua` and `definition.lua` name none themselves. Such an action can't have a key that Vim needs: `belongsToVim` in `keymap/vim.go` decides, and `TestVimsKeysAreRefused` compares that with the manual and the mappings of the Neovim that is installed. If a new version adds a key, that test says so.
- A key is written as Bubble Tea calls it; `TestWrittenKeysArrive` compares the two.

### Lists and saved queries
- The history and the saved queries are rows of `lists` in `app/list.go`, shown as a `Detail`. A row says how to load a list and what a line of it stands for; opening, closing and putting text into the editor are the same for all.
- `f` filters (`app/filter.go`). `Detail.Rows` has all rows and `Places` says which of them show, so a row number means nothing by itself: ask `Detail.selected` for the entry or query behind it. Other rows come in through `refill`, which keeps the selection and the filter.
- `match` ranks each word by where it is: a whole name, the start of one, of a part of one, anywhere, or only initials (`oi` for `order_items`). Typing on may only take lines away; a test checks that with random text.
- Saving uses the prompt of the export (`Saving`, with `Query` set): the shell checks the name first, and any change to it makes the answer void. `:NvsqlSave name` goes the same way, so it can't replace a file without a `y`.
- A saved query is an ordinary file, and its name is the name. So a name must not lead out of the folder or hide the file (`checkTitle`). Users edit these files: `files.Texts` must cope with whatever is there.
- `sqltext.Closed` adds a missing delimiter, or the next statement would become a part of the last.

### Explain
- Keys with `K` only look, keys with `Enter` run something. Keep it that way.
- `g K` sends the statement like Enter does, and `app/explain.go` shows the plan as a `Detail`. A `Binding` marked `Inside` is only described: Neovim must get its keys at once, or `fg` would wait for another key.
- `db.Explainer` is optional and uses the session, so that temporary tables count. MySQL works out some subqueries while it plans: a plan can be slow, can be cancelled, and keeps the session busy (`state.Planning`) until the answer comes, also after the user has closed it.
- An adapter returns `db.Step`s, never the database's own text. `Syntax.Explained` lists what has a plan.
- `g Enter` (`db.Measurer`) runs the statement, so it refuses whatever `sqltext.Changes` says may change something, whatever `prompt_for_mutations` is, and whatever calls a function we don't know, unless the database keeps those from changing anything (`Syntax.MeasuresSafely`). Only the purpose `ToRun` runs a statement as it is: a new purpose must not fall through to running.
- An adapter says what a step does (`Step.Does`), and `app/notes.go` decides whether that is worth a note. Below a `LIMIT` a scan gets none, unless it was measured. A wrong estimate spoils those above it, so only the deepest one gets a note. Where steps took longer than the one above them, time counts twice, and none gets it. Better no note than a wrong one.
- MySQL has a tree for reading, but not for most changes; those use the older table.

### Loading
- Whatever makes the user wait gets a row in `loads` in `app/loading.go`; `ui` asks `app.Loader` for the picture. Everything loading needs an answer, or the loader turns forever.
- `connectionStage` in `ui/connection.go` says what a connection is doing, for the status line and the sidebar alike. In the status line it gives way to whatever the user has to read or answer, so a message that is out of date must go. The pause between two attempts is a load too, because it counts down.
- It shows after 200 ms, so that quick answers don't flicker. `Tick` runs only while something loads: an idle app draws nothing.

### Copying
- `y` in the results starts a copy, and the key after it says of what. Only `y copy` is a hint (`families` in the keymap); the choices show after `y`. Each kind is a binding plus a row in `copies` in `app/copy.go`, which turns a `Run` into text. Copy whole values (`grid.Whole`), never what fits on the screen.
- `internal/clipboard` has the table of programs, such as `wl-copy`. Without one, for example over SSH, the terminal is asked (OSC 52). It never answers, so the message must not claim success.
- Small letters copy the row, capitals all rows we have. We never run a query to copy: if the result was cut off, `Copy.Rest` says so, and points to the export if that would get more.
- `export.Markdown` puts a backslash only before what Markdown would take for its own, so that the text still reads well as it is. After a change, let `cmark-gfm` with its extensions read random cells and compare.
- Never log what is copied. Copies run one after the other, so that the last one wins.

### Search
- `app.Search` is the prompt and the last pattern, one for all panes. Each pane says what there is to search as `places`; the rest is the same everywhere.
- The selection moves while the user types, always from where the search began (`Origin`), and `esc` restores that, also what the search opened in the tree.
- `?` searches backwards, and `n` then does too. `Up` belongs to the prompt and `WentUp` to the last pattern, because a search that was given up changes nothing, as in Neovim.
- In the sidebar it finds names in closed groups, but no columns of closed tables. In the results it looks at whole values, up to `longestValue`.
- `Marked` says what to mark with `theme.Search`. Any key but `n` and `N` takes the marks away.

### Whole rows
- `app.Record` shows one row on as many lines as it takes. It is a view, not a copy: its row and column are those of `Shown(state)`, so everything that acts on a value works there too, and `esc` leads back to that value. It is known by the ID of its result; when that goes, it closes.
- It is the table turned on its side, and so are the keys: `j` and `k` go through the values, `h` and `l` through the rows.
- `grid.Lines` leaves nothing out, not even a space. `grid.Laid` changes only the blanks in JSON. `longestRow` keeps it fast; `y c` still copies everything.

### Exporting
- `e` in the results starts an export. A format is a binding, a row in `exports` in `app/export.go` and one in `export.Layouts`, which writes a file row by row. Never hold all rows of a big result in memory.
- A result that was cut off runs again to get all its rows, but only on the same connection and only if `sqltext.Repeatable` says so. Otherwise the rows we have are written, and the prompt says that these are only the first.
- `app.Saving` is the prompt. It gets every key while it is open. Any change to the name makes the shell's answers about the old one void. A file is replaced only after a `y`.
- `files.Create` writes to a hidden file next to the target and renames it at the end, so a cancelled export leaves nothing. An export that reads from the database keeps the session busy: no query runs until it ends.
- The clock brings the progress: `Ticked` says how many rows are written, so an export only raises a counter and never waits for the screen, not even while nvsql quits. We never count for the bar. If there are more rows than were counted, the bar goes.
- `CountRows` finds the total of a result that was cut off. The user didn't ask for it, so it gives way to everything else in the session, ends after `countPatience`, and fails silently. `count_rows = false` turns it off, for all connections or for one.
- What keeps a session busy is a `job` in `internal/tui`; closing a connection stops its jobs and waits for them.
- Only the first result of a procedure is shown. `Sink.Another` counts the rest, and `RowsOf` says so.
- `db.Streamer` and `db.Counter` are optional. `db.Collect` builds `Run` on top of a stream.

### Sidebar and details
- The sidebar lists the connections or shows what is in the open one, never both: `ListsConnections` decides, and the title says which. The list is there until a connection has worked, and while the user chooses another (`Choice`), which closes nothing yet. In an empty database there is no line, so `Selected` may have none.
- `app.Tree` computes the lines of the sidebar from the state. `fitSidebar` keeps them (`lines`) as long as the schema and `Opened` are the same slices and maps: another input has to go into `fit`. This works only because a state is never changed in place. A line is known by its `Node`, its place in the tree, never by its number, so that the selection survives a reload. If it is gone, its parent is selected.
- The kinds of things in a namespace are rows of the `groups` table in `app/tree.go`; a row also says which keys work there. To add a kind, add a `db.ObjectKind` and a row, and let the adapter list it in `Schema.Objects`; a group without anything stays hidden. The adapter names the group of other namespaces.
- `i` and `s` ask a `db.Inspector`, which is optional and must not wait for a running query.
- `p` looks into a table (`app/look.go`). That is a `Run` with a `Title`, so counting, copying and exporting work, and it needs the session. What it covers waits in `state.Behind`, the user's own result first, until `esc` or until they run something. `Syntax.Browse` says how to read a table, without a limit: we stop reading by ourselves.
- `g d` jumps from a value to the row it refers to (`app/jump.go`). It is a look too, on top of the one before, so `esc` leads back step by step. `db.Literal` writes the value into the statement, and the contract suite checks that it finds the same row, whatever is in it.
- In the user's own results the names of columns prove nothing (`select id as customer_id`), so `g d` first asks where they are from (`app/trace.go`, `db.Tracer`). An `Origin` that isn't certain is empty, and then nothing opens. `Source` tells two rows of one table apart, for keys of several columns.
- MySQL answers with the note of an `EXPLAIN` (`mysql/trace.go`). `limit 0` keeps it from putting values in place of columns, but it still works out some parts of the statement. So we ask only about statements that may run again. After a `create` or a `use` the names may mean something else (`State.Moved`).
- `pragma trusted_schema` stays on: turning it off broke honest views and kept out nothing dangerous. `TestSchemasCanDoNoHarm` notices if an update changes that.
- SQLite has no `Tracer`: its Go library hides the name of the original column, and the one in the result may be another's.
- What may keep a session busy is a row of `uses` in `app/query.go`, which also says how to stop it. `ctrl+c` means the same in every pane.
- IDs of runs come from `state.Runs`, because going back to an older result must not give an ID twice.
- What `i` shows about a table is a `Detail` in the results pane: it covers the last result but never replaces it. `i` leaves the focus alone, for skimming; `I` moves it there at once, not when the answer comes. `esc` closes it and leads back to the sidebar, or to the table where a link was followed to get here (`Detail.Last`). `app.Shown` says which of the two is there.
- A definition opens in one read-only tab in Neovim (`definition.lua`) and takes the focus, but only if the user is still on that table: otherwise their next keys would go astray. `OpenQueries` closes the tab, because it belongs to the connection before. When the user closes it, the focus goes back to the sidebar.
- An adapter returns `db.About` as data, and `sections` in `app/about.go` makes the rows. `Detail.Links` says what each row leads to; a row with a link has the keys of `keymap.Linked`. Only what is unusual is in `Details`, such as `on delete cascade`.
- `Question.From` says where a definition was asked for. It takes the focus only if the user is still at that line there, and closing it leads back there (`state.Reader`).

### PostgreSQL
- To PostgreSQL a cancel is an error: it spoils an open transaction, and undoes what the statement did. So `stream` can stop in two ways. It asks for `someRows` at a time, and then for no more, or it asks for `allRows` and cancels. The first is always safe, but uses only one core: a big scan took more than twice as long. So `allRows` is only for a statement that reads, outside a transaction (`batchFor`).
- For the same reason nothing that nvsql runs by itself may fail in the user's transaction. `Guard` gives that a savepoint, and what would need `psql` (`copies`) is never sent.
- The driver reads `~/.pgpass`, `PGPASSWORD` and more by itself. `settingsFor` overrules all of it: only the config and the keyring count.
- `names` is a second connection for all that must not wait for a query. It opens when needed and again when it has died, only reads, and gives up on locks, because the user's own transaction may hold them. Its `search_path` is empty, so that definitions name every schema; `within` leaves out the one we are in.
- `searchPath` asks the user's session with `SHOW`, which takes no snapshot: after a `select`, `set transaction` would no longer work. While the session is busy the last answer counts. So `set` and `rollback` are in `reshaping`, and so is `commit`, because the second connection sees only what is committed.
- A question to the catalog says how many columns its rows have (`query.columns`, `expecting`). Whoever reads them relies on it, and a row that lacks one would end nvsql. `TestGarbledAnswers` asks each question through a middleman that shortens the rows.
- Whoever uses `session.conn` holds `busy`. Ask `status()` for the state of the transaction, not the driver.
- Several functions can share a name, so the types of the arguments are part of `Object.Name`; `routineName` writes them for the list and for finding it again. A trigger's name only counts for its table: `Object.Of`.
- `definition.go` writes tables from the catalog. `TestDefinitionsMakeTheSameAgain` runs the result in an empty schema and compares the catalogs: add to `everything` what a table can have.
- `Trace` lets PostgreSQL describe a statement, which runs nothing (`TracesUnrun`), and does the same with the definition of a view to get to the table below. Two uses of one table look the same there, so a `Source` is only given if `once` is sure that there is one use.
- Vim's SQL files misread PostgreSQL (`#>>`, `$$`), so `internal/nvim/postgres.vim` is ours. `TestColouredWordsAreReal` compares its words with the server's; leave out words that people name columns after.
- `explain.go` turns plans into what `notes` expects. A scan says only what its filter leaves, so `Step.Read` has the size of the table from the catalog. Loops can be processes (`db.Shares`), and `ms` is spread over them. `withCTEs` moves a CTE below the step that reads it, because its time is a part of that step's.
- `Measure` runs in a read-only transaction, or in a savepoint that only reads, and rolls back: a function doesn't say that it changes something.
- A commit can fail after the answer to its statement: at `Sync`, which `exchange.end` sends exactly once. The server answers each one, so a second one shifts all later answers.
- A pooler such as PgBouncer refuses unknown settings of a connection, and gives a connection to others. So `names` sets what it needs at the start of each batch (`setUp`), until its end.
- We speak the protocol ourselves, on the connection that `pgconn` opens, because the driver can't ask for some rows. `exchange.go` decides what to do about each message and is pure: test it with a list of messages, without a server. `stream.go` only sends and receives.

### Database adapters
Assume nothing about how a database behaves. Required operations stay minimal; everything else is an optional interface or data the adapter provides. No driver types leave an adapter, and every adapter passes one shared contract test suite.

To add a database: write a package that implements `db.Adapter`, run `dbtest.Run` on it, and add it to `adapters` in `cmd/nvsql/main.go`. The config file, password handling and sidebar follow from its `Description`.

### Connections
- There is one connection at a time. Choosing another lets go of the old one first, so nobody runs a query on the wrong database. Closing it takes its time while the new one opens.
- Disconnecting takes a new ID too, so that a plan or an export that still ends on the old one keeps nobody waiting. The queries stay in the editor until another connection brings its own.
- Every attempt has an ID, and answers carry it. `app` ignores late answers and closes connections nobody waits for any more.
- `Dropped` means that a connection worked and is gone. The tree stays, and anything that needs the database connects again (`reopenFor`). `auto_reconnect` does so at once, with the pauses in `retries`. Never retry a rejected password by ourselves.
- A new session lacks the old one's transaction, temporary tables and current database. So `Next` holds only statements that change nothing. Others are dropped with a message.
- An idle connection is checked every `heartbeat`. The chain of `CheckDue` events ends with its connection ID. While something uses the session there is no check: it finds out by itself.
- `setup` is a command that lives as long as its connection. `setups` in `internal/tui` guarantees that none outlives nvsql, and `guard` in `internal/setup` that this holds even if nvsql is killed: a shell whose input ends with us. It stops after the session has closed, and the next one starts once it is gone, because both may want the same port. If the port was taken beforehand, only a command that has finished is trusted.
- `Preparing` lasts until `SetupReady`. That event only changes what we say: the connection may be there before it arrives.
- What a setup command writes may be secret: show it, but never log it, nor the command.
- A server that isn't on this machine must encrypt, and no setting changes that. `secure.Local` decides by the address we have reached, never by the name. So the MySQL adapter dials by itself (`mysql/connect.go`), and `keepSafe` in PostgreSQL looks at each attempt before anything is sent. This holds for every connection of a session, also those for names and for cancelling.
- `tls` means the same for every database: `secure.Fields` has the settings and `secure.Config` turns them into what Go needs. A setting that would mean nothing is an error (`Field.Needs`). `db.Unverified` makes the sidebar say that nobody checked who the server is; on this machine there is no such note.
- No password goes readable over a connection that isn't encrypted, on this machine either, since a port may be a tunnel; only a socket may have it. `mysql/login.go` replaces two of the driver's plugins, because theirs would hide it with a key from whoever answers. In PostgreSQL `keepSafe` decides for each attempt, as `preferred` tries twice. `db.ErrPasswordExposed` isn't a rejection: nobody knows whether the password was right, so `app` forgets it if it hasn't worked yet.
- Passwords travel as `db.Secret`, which prints as `[hidden]`. Call `Reveal` only where the text is really needed.

### Command line
- `options` and `commands` in `internal/cli` drive parsing, the usage text and completion.
- The manual page is made from the same tables, the example config and the functions that find our files. A test gives it to the real `man`, which must not complain, and looks for every entry in what it shows.
- The scripts in `cli/scripts` know no commands: they call `nvsql __complete` with the words so far, and `cli.Suggestions` decides. So an installed script stays right after an update. Keep that call as it is, because old scripts use it.
- It must write nothing but suggestions, not even if the config is broken: that would land in the line being typed.
- A connection's name can hold anything. `TestShellsComplete` types into real shells and compares the arguments that arrive. Without zsh, fish or `man` the tests skip them, unless `NVSQL_REQUIRE_SHELLS` is set, as in CI.

## Style
- **Data over code:** prefer a table that is looped over to a chain of branches. Options and key bindings are tables, and help text is generated from them.
- **Pure by default:** a function that does I/O belongs in the shell.
- **Mutation stays local:** a function may mutate only values it created. Pass state by value. Copy slices and maps (`slices.Clone`, `maps.Clone`) before changing them, because copying a struct still shares them. Package-level tables are read-only.
- **Closed sets:** use an interface with an unexported marker method and a `//sumtype:decl` comment, or a typed constant. `gochecksumtype` and `exhaustive` report switches that miss a case. Don't add a `default` that hides one.
- **Stay idiomatic:** plain loops are fine. Use typed structs, not generic maps, except for query rows.
- Define interfaces where they are used, and keep them small. Wrap errors with `%w` and context. Return errors; where one is dropped, a comment says why, unless it is plain.

## Testing
- A test must not build anything: in CI nothing is cached for that, and it takes the time from tests that measure theirs. `TestMain` in `cmd/nvsql` shows how a test program can stand in for nvsql.
- `app`: play a list of keys or events, then compare the resulting state and effects.
- Rules that must hold everywhere, such as "panes never overlap", are tested across many inputs, not a few examples.
- `ui`: golden files in `testdata/`. After an intended change run `go test ./internal/ui -update` and review the diff.
- Shell: a few integration tests against the real thing. `nvim` tests compare our grid with what Neovim says is on its screen; `tui` tests run the whole app in a terminal emulator. Both need `nvim` installed.
- Database tests use a throwaway MySQL and PostgreSQL: start them with `just test-db`. Without them `just test` skips them; `just test-all` fails instead. Never test against another database.
- CI's tests should take less than two minutes. `scripts/test.sh` uses the race detector only for the packages it lists, those that do several things at once: add a new shell package there.
- A test that measures time compares two measurements if it can, such as a short history and a long one. A fixed limit fails on a slower machine. For how work grows, compare with something linear on the same input (`TestLongFilesAreCheap`): sizes far apart differ in garbage collection and interruptions too.
- A query can outlive the program that asked for it. An experiment on a test database gets a time limit on the server, or it locks tables for hours.
- Tests that do random things take their seeds from `testkit.Seeds`: the same few in CI, new ones for as long as we like with `just test-long 5m 30s`, before a release. That also runs the fuzz targets. `NVSQL_SEED` repeats a round that failed; the bug it found then gets a small test of its own.
- `TestTheWholeApp` (`ui`) plays random keys and events against a pretend shell and checks the rules that hold everywhere, such as "nothing that changes data runs without a yes" and "there is always a way out". A new effect needs a case in its `perform`, and has to come up.
- `bad lines` in the contract suite puts a forwarder between an adapter and the real server, which cuts the line, falls silent or spoils bytes. Every call must come back, and leave nothing behind.
- When breaking code on purpose, start from a green suite. Otherwise "caught" means nothing. `tools/mutate.py` sees to that: it takes a list of breaks and says which ones no test notices. Lists grow old quickly, so don't keep them.
- `tools/drive.lua` plays keys into the real app and prints the screens. Use it before you say that something works. Helpers that outlive a step belong in `tools/`; `scripts/` is for what users, CI and releases need.
- For a server that isn't local, tests use this machine's own network address (`dbtest.Elsewhere`).
- Speed: a key should reach the screen well within 16 ms. Check with `go test ./internal/ui -bench .` on an otherwise idle machine.
- Don't test getters or the standard library.

## Product rules
- Keys follow Neovim idioms. Don't invent bindings where Vim already has one.
- Passwords live only in the OS keyring, never in config, logs or error messages. Don't log key presses or SQL text. Only the history holds SQL, and `history = false` turns it off. What users save themselves is theirs, whole.
- Never re-run a query automatically after a reconnect; it may have changed data.
- v1 has no cell editing. What may change something asks first, unless `prompt_for_mutations = false`.
- Neovim runs the built-in `config.lua` unless `editor.config` is set, which replaces it entirely.
- The theme is light or dark, like the terminal's background; `theme = "terminal"` takes every colour from its palette. Exact colours belong in `light.toml` and `dark.toml`, never in the code.

## Releases
- Versions follow Semantic Versioning. Before 1.0.0 a minor version may break the config file, keys, command line, file locations or what `docs/neovim.md` promises; a patch never does.
- The git tag is the only place where the version is written. Go puts it into the program (`versionOf`).
- A change that users notice gets a line under `## [Unreleased]` in `CHANGELOG.md`, in the same commit.
- To release: rename that heading to the version and date, add its link at the bottom, commit, push, wait for CI, then `git tag -a v0.2.0 -m v0.2.0` and push the tag. `release.yml` tests again, runs `scripts/dist.sh` and publishes. Only the user pushes tags. Never move a published tag: release a patch instead.
- Known vulnerabilities (`scripts/vulnerabilities.sh`) stop a release, and are looked for every day. Go's own are fixed by a new Go: raise the version in `go.mod`, which CI and releases use. Dependabot doesn't do that, nor for the versions of `golangci-lint`, `govulncheck` and Neovim in the workflows and scripts.
- `modernc.org/libc` and `modernc.org/memory` stay at exactly the versions in the `go.mod` of our `modernc.org/sqlite`: SQLite is only tested with those. `go get -u` raises them, so put them back.
- Pin actions to a commit, not to the object of a tag: `git ls-remote` shows the commit with `^{}` behind the tag.
- The archives must stay reproducible, byte for byte: `SECURITY.md` promises it. So nothing in `dist.sh` may depend on the time, the machine or the folder.
- After a change of `release.yml`, start it by hand on `main` (Actions, Release, Run workflow): it does all but publish.
- Before a release, run `just test-long`.
- Once it is published, `just aur update` writes the version and checksums into `packaging/aur/PKGBUILD`; commit that. `just aur commit` prepares the push to the AUR, which the user does. There is no account yet, so that part was only tried on a local repository.

## Commands
`just run [args]`, `just test`, `just test-all`, `just test-race`, `just test-long`, `just lint`, `just mutate breaks.toml`, `just drive config.toml steps.lua`, `just build`, `just dist`, `just vulnerabilities`, `just test-db`, `just test-db-stop`.

The project is cgo-free: the justfile sets `CGO_ENABLED=0`. Set it yourself when running `go` directly on a machine without C headers. (`go test -race` does need cgo: use `just test-race`. Run it after touching goroutines; CI runs it too, on two versions of Neovim.)
