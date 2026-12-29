# nvsql

A database client for the terminal, built around Vim keys. The query editor is a real
Neovim, next to a tree of your tables and a pane with the results.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/main-dark.png">
  <img alt="A tree of tables on the left, a query in Neovim on the right, and its result below" src="docs/images/main-light.png">
</picture>

nvsql is young. MySQL 8 and later works well, SQLite has the basics, and PostgreSQL is
planned.

## Requirements

You need:

- **[Neovim](https://neovim.io) 0.12 or later**, as `nvim` in your `PATH`
- **Linux or macOS.** Our tests run on Linux only, so on macOS expect surprises, and please
  tell us about them.
- **A database:** MySQL 8 or later, or an SQLite file

These are optional, and nvsql uses them if they are there:

| Program | For | Without it |
| --- | --- | --- |
| [sql-formatter](https://github.com/sql-formatter-org/sql-formatter), with `npm install -g sql-formatter` | formatting SQL with `gq` | `gq` doesn't format SQL |
| `wl-copy` (Wayland), `xclip` or `xsel` (X11), `pbcopy` (macOS) | copying | your terminal is asked to copy, and not every terminal does |
| A keyring, such as GNOME Keyring, KWallet or the macOS Keychain | storing passwords | nvsql asks each time you start it |

## Install

Download nvsql from the [releases](https://github.com/astridlyre/nvsql/releases), unpack
it, and put `nvsql` somewhere in your `PATH`.

Or build it, with [Go](https://go.dev) and [just](https://just.systems):

```sh
git clone https://github.com/astridlyre/nvsql.git
cd nvsql
just build    # makes build/nvsql
```

There are also [shell completion and a manual page](docs/shell.md).

## First steps

1. Write a config to start from. This overwrites one that is already there.

   ```sh
   mkdir -p ~/.config/nvsql
   nvsql --example-config > ~/.config/nvsql/config.toml
   ```

2. Change the connections in it to yours:

   ```toml
   [[connections]]
   name = "local"
   adapter = "mysql" # or "sqlite", with file = "~/notes.db"
   host = "127.0.0.1"
   port = 3306
   user = "app"
   database = "shop"
   ```

3. Store the password in your keyring, or skip this and let nvsql ask:

   ```sh
   nvsql password set local
   ```

4. Run `nvsql`, and press `enter` on the connection. `ctrl+w l` takes you to the query
   pane, where `enter` runs the statement under the cursor.

The database is only reachable through SSH or something else?
[Let the connection open the tunnel](docs/connections.md#through-a-tunnel).

## Keys

The line at the bottom shows what is useful now, and `ctrl+w ?` shows every key.

| Where | Key | Does |
| --- | --- | --- |
| Everywhere | `ctrl+w` and `h` `j` `k` `l` | go to another pane |
| | `g l` | list what you ran |
| Query | `enter` | run the statement under the cursor, or the selection |
| | `g K` | show its plan, without running it |
| Sidebar | `p` `i` `s` | show a table's first rows, its indexes and relations, or how it was created |
| Results | `enter` | show the whole row |
| | `y c` | copy the value; `y` shows what else can be copied |
| | `e j` `e v` | export all rows as JSON or CSV |
| | `q` | go back one step |
| Outside the query | `/` | search |
| | `ctrl+q` | quit |

[All of them, and how to change them](docs/keys.md)

## What it does

- **Write queries in Neovim**, with its own small config or [with yours](docs/neovim.md).
  Each connection's queries are saved for you.
- **Complete** tables, columns, and whole joins from the foreign keys.
- **See mistakes** [in the statement](docs/guide.md#mistakes), where the database found them.
- **Look around:** tables, views, procedures and events, with their columns, indexes,
  relations and definitions.
- **Follow a foreign key** from a value to the row it refers to.
- **Understand slow queries:** [plans](docs/guide.md#query-plans) say where to look first.
- **Copy** a value, a row or all rows, as JSON, CSV or Markdown, and **export** whole
  results.
- **Find it again**, in the [history](docs/guide.md#history) or among your
  [saved queries](docs/guide.md#saved-queries).
- **Make it yours**, with [other keys](docs/keys.md#your-own-keys) and
  [your own theme](docs/theme.md). By default it is light or dark, like your terminal.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/plan-dark.png">
  <img alt="The plan of a query, with estimated rows and costs for each step" src="docs/images/plan-light.png">
</picture>

## What it is careful about

- **Your data:** nvsql asks before it runs anything but `SELECT`, `SHOW` and the like, and
  before it leaves an open transaction. It never repeats a query by itself after the
  connection was lost.
- **Your passwords:** they are only ever in your keyring, never in the config or the log.
- **Your history:** what you run is kept in a file that only you can read, without
  statements that may contain a password. `history = false` turns it off.

## Read more

| | |
| --- | --- |
| [Guide](docs/guide.md) | how everything behaves, from running statements to reading plans |
| [Connections](docs/connections.md) | tunnels, passwords, and what happens when one is lost |
| [Keys](docs/keys.md) | the keys, and how to change them |
| [Neovim](docs/neovim.md) | using your own Neovim config |
| [Themes](docs/theme.md) | light, dark, your terminal's colours, or your own |
| [Shell](docs/shell.md) | completion and the manual page |
| [Changelog](CHANGELOG.md) | what changed in each version |

## Work on it

```sh
just run         # run it from the source
just test        # skips the MySQL tests if there is no test database
just test-db     # start a throwaway MySQL in Docker, on port 3399
just demo light  # try nvsql on an invented bookshop in it, or: just demo dark
just test-all    # all tests; needs that database
just test-race   # the same with the race detector; needs a C compiler
just lint        # needs golangci-lint
```

GitHub runs the linter and `just test-race` for every pull request, on the oldest Neovim we
support and on a current one.

The core is pure: a function takes the state and an event, and returns the next state and
what to do. [CLAUDE.md](CLAUDE.md) explains the architecture and how features are built.

## Licence

[MIT](LICENSE)
