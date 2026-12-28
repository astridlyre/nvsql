# nvsql

A vim-centred TUI for working with databases: run queries, explore schemas, benchmark and optimise. It embeds Neovim as the query editor. MySQL comes first, then SQLite, then PostgreSQL.

## Working together
- The user is learning Go project work and knows the language basics. By default, guide: explain, set a small task with a check, then review their code.
- Write the code yourself only when asked to take the lead. Explain the choices that aren't obvious.
- The user likes Clojure, TDD and data-oriented design. Comparisons with Clojure or re-frame are welcome.

## Architecture: functional core, thin I/O shell

    input ─▶ Event ─▶ app.Update(State, Event) ─▶ State ─▶ ui.Render ─▶ screen
                             │
                             ▼
                        []Effect (data) ─▶ shell runs it ─▶ Event

- **State** is one plain value. **Events** say what happened. **Effects** say what the shell should do.
- `app.Update` is pure. It returns effects as structs, never functions, so tests can compare them.
- Only the shell touches the terminal, network, processes, files, clock or keyring.
- Pure packages never import shell packages. `depguard` in `.golangci.yml` enforces this: add each new pure package to its file list.

### Packages today
| Package | Kind | Role |
|---|---|---|
| `cmd/nvsql` | shell | Wiring only |
| `internal/tui` | shell | Turns Bubble Tea messages into events, runs effects |
| `internal/app` | pure | State, events, effects, `Update` |
| `internal/cli` | pure | Options table, argument parsing, usage text |
| `internal/keymap` | pure | Key bindings table |
| `internal/ui` | pure | Renders state to text |

### Planned (create a package only when a test needs it)
- Pure: `config`, `conn`, `sqltext`, `schema`, `result`, `export`, `explain`, `bench`, `screen`
- Shell: `mysql`, `sqlite`, `postgres`, `nvim`, `proxy`, `keyring`, `clipboard`

## Style
- **Data over code:** prefer a table that is looped over to a chain of branches. Options and key bindings are tables, and the help text is generated from them.
- **Closed sets of types:** use an interface with an unexported marker method and a `//sumtype:decl` comment. `gochecksumtype` then reports type switches that miss a case. Don't add a `default` case that hides one.
- **Immutability by convention:** pass state by value. Copy slices and maps (`slices.Clone`, `maps.Clone`) before changing them, because copying a struct still shares them.
- **Stay idiomatic:** plain loops and local mutation inside a pure function are fine. Use typed structs, not generic maps, except for query rows.
- Define interfaces where they are used, and keep them small. Wrap errors with `%w` and context.

## Testing
- Write the failing test first. Test behaviour and edge cases, not getters or the standard library.
- Pure packages: table tests; for `app`, compare the resulting state and effects for a sequence of events.
- `ui`: golden files in `testdata/`. After an intended change run `go test ./internal/ui -update` and review the diff.
- Shell: a few integration tests against the real thing.

## Product rules
- Passwords live only in the OS keyring, never in config, logs or error messages.
- Never re-run a query automatically after a reconnect; it may have changed data.
- v1 has no cell editing.
- Neovim starts with `--clean` unless `editor.config` is set.

## Commands
`just run [args]`, `just test`, `just lint`, `just build`. Run test and lint before calling work done.

The project is cgo-free: the justfile sets `CGO_ENABLED=0`. Set it yourself when running `go` directly on a machine without C headers. (`go test -race` does need cgo.)
