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
- Pure packages never import shell packages. `depguard` in `.golangci.yml` enforces this: add each new pure package to its file list.

### Packages
| Package | Kind | Role |
|---|---|---|
| `cmd/nvsql` | shell | Wiring only |
| `internal/tui` | shell | Turns Bubble Tea messages into events, runs effects |
| `internal/logfile` | shell | Opens the log file |
| `internal/app` | pure | State, events, effects, `Update`, pane layout |
| `internal/cli` | pure | Options table, argument parsing, usage text |
| `internal/keymap` | pure | Key bindings table, key sequences, hints |
| `internal/ui` | pure | Renders state to text |

Create a package only when a test needs it.

### Database adapters
Assume nothing about how a database behaves. Required operations stay minimal; everything else is an optional interface or data the adapter provides. No driver types leave an adapter, and every adapter passes one shared contract test suite.

## Style
- **Data over code:** prefer a table that is looped over to a chain of branches. Options and key bindings are tables, and help text is generated from them.
- **Pure by default:** a function that does I/O belongs in the shell.
- **Mutation stays local:** a function may mutate only values it created. Pass state by value. Copy slices and maps (`slices.Clone`, `maps.Clone`) before changing them, because copying a struct still shares them. Package-level tables are read-only.
- **Closed sets:** use an interface with an unexported marker method and a `//sumtype:decl` comment, or a typed constant. `gochecksumtype` and `exhaustive` report switches that miss a case. Don't add a `default` that hides one.
- **Stay idiomatic:** plain loops are fine. Use typed structs, not generic maps, except for query rows.
- Define interfaces where they are used, and keep them small. Wrap errors with `%w` and context.

## Testing
- `app`: play a list of keys or events, then compare the resulting state and effects.
- Rules that must hold everywhere, such as "panes never overlap", are tested across many inputs, not a few examples.
- `ui`: golden files in `testdata/`. After an intended change run `go test ./internal/ui -update` and review the diff.
- Shell: a few integration tests against the real thing.
- Don't test getters or the standard library.

## Product rules
- Keys follow Neovim idioms. The exception is `e`, `q` and `r`, which jump to the sidebar, query and results. They work only outside the query pane, where Neovim needs those keys.
- Passwords live only in the OS keyring, never in config, logs or error messages. Don't log key presses or SQL text.
- Never re-run a query automatically after a reconnect; it may have changed data.
- v1 has no cell editing. `UPDATE` and `DELETE` run without a confirmation.
- Neovim starts with `--clean` unless `editor.config` is set.

## Commands
`just run [args]`, `just test`, `just lint`, `just build`.

The project is cgo-free: the justfile sets `CGO_ENABLED=0`. Set it yourself when running `go` directly on a machine without C headers. (`go test -race` does need cgo.)
