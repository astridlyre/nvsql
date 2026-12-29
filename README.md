# nvsql

A database client for the terminal, built around Vim keys. The query editor is a
real Neovim, next to a tree of your tables and a pane with the results.

```
                       │
 shop                  │  select id, name, city from customers;
   Tables  2           │
     customers         │
       id  integer     │
       name  text      │
       city  text      │
     orders            │
   Views  1            │
                       │
                       │
                       ├─ 3 rows  0.6 ms ───────────────────────────────────────────
                       │  id   name     city
                       │   1   Ada      London
                       │   2   Grace    New York
                       │   3   Edsger   NULL
                       │
 shop   enter run                                                     ctrl+w ? keys
```

nvsql is young. MySQL 8 and later works well, SQLite has the basics, and
PostgreSQL is planned.

## What it does

- **Write queries in Neovim**, with its own small config or
  [with yours](docs/neovim.md). Each connection's queries are saved for you.
- **Complete names** of tables and columns as you type, and whole joins from the
  foreign keys.
- **Look around:** tables, views, procedures and events, with their columns,
  indexes and definitions.
- **Read a whole row**, with long texts in full and JSON laid out.
- **Copy** a value, or a row as JSON or CSV.
- **Export** a whole result as JSON or CSV.
- **Ask first** before a statement that may change something. You can turn that
  off.
- **Connect through a tunnel**, such as SSH, and connect again when it breaks.
- **Keep passwords** in your system's keyring, never in a file.
- **Follow your terminal**, light or dark, or [a theme of yours](docs/theme.md).

## Install

You need [Neovim](https://neovim.io) 0.12 or later. Download nvsql for Linux or macOS
from the [releases](https://github.com/astridlyre/nvsql/releases), unpack it, and put
`nvsql` somewhere in your `PATH`. Our tests run on Linux only, so on macOS expect
surprises, and please tell us about them.

To build it yourself you need [Go](https://go.dev) and [just](https://just.systems):

```sh
git clone https://github.com/astridlyre/nvsql.git
cd nvsql
just build    # makes build/nvsql
```

[CHANGELOG.md](CHANGELOG.md) says what changed in each version.

### Completion in your shell

`nvsql completion` prints a script that completes commands, options and the names of
your connections. You only need to do this once: the script asks nvsql what fits.

- **bash**, with the `bash-completion` package:

  ```sh
  mkdir -p ~/.local/share/bash-completion/completions
  nvsql completion bash > ~/.local/share/bash-completion/completions/nvsql
  ```

  Without that package, add `source <(nvsql completion bash)` to `~/.bashrc`.
- **zsh**: add this to `~/.zshrc`, after the line with `compinit`:

  ```sh
  source <(nvsql completion zsh)
  ```

- **fish**:

  ```sh
  mkdir -p ~/.config/fish/completions
  nvsql completion fish > ~/.config/fish/completions/nvsql.fish
  ```

### Manual page

`nvsql --man | man -l -` shows it. To read it with `man nvsql`:

```sh
mkdir -p ~/.local/share/man/man1
nvsql --man > ~/.local/share/man/man1/nvsql.1
```

This works if `~/.local/bin` is in your `PATH`. If you set `MANPATH` yourself, `man`
looks only there. Start it with a colon, as in `MANPATH=":$HOME/other/man"`, and it
looks in the usual folders too.

Write the page again after an update: unlike the completion script, it doesn't change
by itself.

## Connect

Start with an example config and change the connections in it. The second command
overwrites a config that is already there.

```sh
mkdir -p ~/.config/nvsql
nvsql --example-config > ~/.config/nvsql/config.toml
```

A connection looks like this:

```toml
[[connections]]
name = "local"
adapter = "mysql" # or "sqlite", with file = "~/notes.db"
host = "127.0.0.1"
port = 3306
user = "app"
database = "shop"
```

Store its password in your keyring, or let nvsql ask each time you start it:

```sh
nvsql password set local
```

### Through a tunnel

If the database can only be reached through something else, let the connection
run it with `setup`. nvsql starts the command, waits until the port answers,
connects, and stops the command again when you leave the connection.

```toml
[[connections]]
name = "work"
adapter = "mysql"
port = 3307
user = "app"
setup = "ssh -N -o ExitOnForwardFailure=yes -L 3307:db.internal:3306 bastion"
```

Or with AWS Systems Manager:

```toml
setup = """
aws ssm start-session --target i-0123456789abcdef0 \
  --document-name AWS-StartPortForwardingSessionToRemoteHost \
  --parameters host=db.internal,portNumber=3306,localPortNumber=3307
"""
```

- Keep the command in the foreground: no `-f` and no `&`.
- It has no terminal, so it can't ask for a password or a passphrase. Log in or
  unlock your key first.
- It has 30 seconds. `setup_timeout = 120` gives it more.
- If another program already uses the port, nvsql doesn't connect: it could be
  the wrong database.

### When a connection is lost

nvsql notices within about half a minute, or when you run a query. Your next query
connects again. To connect again at once, set `auto_reconnect = true`, at the top
of the config or for one connection.

A new session has none of the old one's transactions, temporary tables or
variables. That's why nvsql never repeats a query that was cut off. A statement
that may change something doesn't reconnect and run in one go either: press
`enter` again once you are connected.

### Start

Then run `nvsql`. It starts at your connections, so press `enter` to connect. The
sidebar then shows what is in that database. `-` leads back to the list to choose
another connection, and the open one stays open until you do. `X` disconnects.

## Keys

The line at the bottom shows what is useful now, and `ctrl+w ?` shows every key.
These get you started:

| Where             | Key                          | Does                                                 |
| ----------------- | ---------------------------- | ---------------------------------------------------- |
| Everywhere        | `ctrl+w` and `h` `j` `k` `l` | go to another pane                                   |
|                   | `g` `l`                      | list what you ran; `enter` puts it in the query pane |
|                   | `g` `s`                      | list the queries you saved with `:NvsqlSave`         |
|                   | `ctrl+w p`                   | go back to the pane before                           |
| Query             | `enter`                      | run the statement under the cursor, or the selection |
|                   | `g K`                        | show the plan of that statement, without running it  |
|                   | `g` `enter`                  | run it, and show the plan with what really happened  |
|                   | `ctrl+c`                     | cancel the running query or plan                     |
| Sidebar           | `enter`                      | connect, or open and close                           |
|                   | `p`                          | show a table's first rows; `esc` goes back           |
|                   | `i`                          | show its indexes, relations and triggers; see below  |
|                   | `I`                          | the same, and go there                               |
|                   | `s`                          | show how something was created; `q` closes it        |
|                   | `-`                          | choose another connection; `esc` goes back           |
|                   | `X`                          | disconnect                                           |
|                   | `ctrl+l`                     | load the names again, or connect again               |
|                   | `ctrl+c`                     | stop connecting                                      |
| Sidebar, results  | `/` or `?`                   | search down or up; `n` goes on, `N` the other way    |
| Results           | `enter`                      | show the whole row; `h` and `l` go to the next ones  |
|                   | `g d`                        | go to the row that a foreign key refers to           |
|                   | `esc`, `q` or `ctrl+o`       | go back one step                                     |
|                   | `y c`                        | copy the value                                       |
|                   | `y j` `y v` `y m`            | copy the row as JSON, CSV or a Markdown table        |
|                   | `y J` `y V` `y M`            | the same for all rows; CSV gets the column names     |
| | `e j` | export all rows as JSON |
| | `e v` | export all rows as CSV |
| Outside the query | `ctrl+q`                     | quit                                                 |

Neovim's own keys work in the query pane, so `:qa` quits as well.

#### Your own keys

The keys of nvsql can be others. `nvsql --example-keys` prints them all, for you to copy
what you want to change into the config file:

```toml
[keys]
"run statement" = ["enter", "f5"]
"copy value" = "Y"
"disconnect" = "ctrl+x"
"back" = ["esc", "backspace"]
```

An action gets these keys instead of all it had. If two actions would share a key, or
one key would hide a longer one, nvsql says so and doesn't start. `ctrl+w`, `ctrl+c`,
`:` and the keys in prompts and questions always stay the same. The hints and
`ctrl+w ?` show your keys.

What works in the query pane can't have Vim's own keys, or you could no longer edit.
Free are, for example, `f5`, `alt+x`, and any key after `space`, `,` or `\`. Keys for
Neovim itself belong in [your Neovim config](docs/neovim.md).

### Mistakes

When a statement fails, the results show the whole message. In the editor the place
is underlined, with a short message behind the line:

```
select id, nme   Unknown column 'nme' in 'field list'
           ~~~
```

`ctrl+j` and `ctrl+k` in normal mode jump there, and so do Neovim's own `]d` and
`[d`. The mark goes away when you change those lines or run something else. If the
database doesn't say enough to be sure of the place, only the message shows, at
the start of the statement.

### Query plans

`g K` shows how the database would carry out the statement under the cursor, or the
selection. A step gets its rows from the steps that are one deeper. `rows` and
`cost` are the database's estimates; SQLite gives none. `esc` in the results goes
back to the last result, and `y c` copies a step that doesn't fit.

A coloured `note` says where to look first:

| Note                     | Meaning                                                           |
| ------------------------ | ----------------------------------------------------------------- |
| `whole table`            | reads 1,000 rows or more without an index                         |
| `whole index`            | the same, but reads all of an index                               |
| `big sort`               | sorts 10,000 rows or more                                         |
| `big temporary table`    | the same, to group rows or to drop doubles                        |
| `expected 80× too many`  | the estimate was at least 10× off; it starts at this step         |
| `70% of the time`        | this step alone, without those below it                           |

The last two need `g` `enter`. A note is a hint, not a mistake: reading a whole
table is right if you want all of it. SQLite doesn't tell how big a table is, so
there every scan of one gets a note.

Nothing is changed. But to make a plan, MySQL may already work out small
subqueries, so it can take a moment.

`g` `enter` does run the statement, but shows how each step went instead of the
rows. This takes as long as running it. Compare `expected` with `rows`: where they
are far apart, the database planned with wrong numbers. Both are for one loop,
while `ms` is the time of all loops, with that of the steps below. The time in the
heading is that of the whole statement. Statements that may change something are
refused, and SQLite can't do this.

### Relations between tables

`i` on a table in the sidebar shows its indexes, the tables it refers to, those that
refer to it, and its triggers. The focus stays, so `j` and `i` skim one table after the
other. `I` does the same and takes you to that list, where `enter` on a relation goes on
to that table, and on a trigger opens its definition. `esc` leads back to the sidebar.

### From a value to its row

In the rows of a table, opened with `p`, `gd` on a value of a foreign key shows the row
it refers to. From there you can go on, and each `esc` leads one step back. The status
line shows `g d` where it leads somewhere.

### In the editor

- The menu offers what can follow: tables, columns, and the words of statements
  such as `show create table`. `ctrl+y` accepts the selected one.
- After `insert into`, `update`, `delete from` and `create table` it also offers a
  snippet, above the names and again after a space. `ctrl+j` goes to the next
  field and `ctrl+k` back, as do `Tab` and `shift+Tab`. A field you leave empty,
  like `<email>`, makes the database refuse the statement.
- Brackets and quotes come in pairs. Typing the closing one goes over it,
  backspace removes an empty pair, and Enter between brackets opens a line. After
  a letter, before a word or inside a string you get only what you type.
- `gq` formats SQL if [sql-formatter](https://github.com/sql-formatter-org/sql-formatter)
  is installed (`npm install -g sql-formatter`): `gqip` does the paragraph under the
  cursor. If it can't, your text stays as it is. Its settings go into
  `~/.config/nvsql/sql-formatter.json`. Without that file, a `.sql-formatter.json` in
  the folder you start nvsql from, or above it, counts. `language` is ignored in
  both: that depends on the connection.
- Undo works across restarts. So what you delete from your queries stays on disk,
  in `~/.local/state/nvim/undo`.
- `K` on a table, an alias or a column shows its columns and types. Press `K` again
  to go into the window, and `q` to close it.

## Good to know

- Nothing changes in your database unless you run it, but what you run is real:
  there is no undo. nvsql asks before anything but `SELECT`, `SHOW` and the like.
  To turn that off, put `prompt_for_mutations = false` at the top of the config.
- To run several statements, select them and press `enter`: `vip` takes the block
  you are in, `ggVG` the whole file. They run one after the other, up to the first
  that fails. Then you see a list of what came of each, where `enter` shows its
  rows and `esc` leads back.
- While a transaction is open the status line says `◆ in transaction`. Quitting or
  choosing another connection would roll it back, so nvsql asks before it does.
- It shows the first 1,000 rows of a result, and counts the rest if that takes
  less than 10 seconds. To turn the counting off, put `count_rows = false` at the
  top of the config, or in a single connection.
- On a server with more than 200,000 columns not all tables are listed, and the
  sidebar says so. Your current database comes first: `use` another one and press
  `ctrl+l` in the sidebar to see its tables.
- `g` `l` lists what you ran on this connection, also in earlier sessions. `enter`
  puts a statement below your queries and doesn't run it; `P` does so with everything
  that ran together. `/` searches. The history is in `~/.local/state/nvsql/history`,
  where only you can read it. A statement that may contain a password is left out,
  but other values in your SQL are kept: `history = false` turns it off, at the top
  of the config or for a single connection. What is already there stays until you
  delete the file.
- `:NvsqlSave top customers` keeps the statement under the cursor under that name, and
  `:'<,'>NvsqlSave` the lines you selected. In the history, `s` does so. `g` `s` lists
  what you saved for this connection: `enter` puts a copy below your queries, `s`
  saves it under another name and `D` deletes it. To change one, save it again under
  the same name. They are ordinary files in `~/.local/share/nvsql/saved`, so you can
  add, edit and rename them there. nvsql leaves nothing out of them, passwords
  included.
- An export has all rows. To get them it runs the statement again, but never one
  that may change something: then you get the rows you see.
- Copying uses `wl-copy`, `xclip`, `xsel` or `pbcopy`. Without one, for example
  over SSH, nvsql asks your terminal, and not every terminal allows that.
- Your queries are in `~/.local/share/nvsql/queries`. The log, in
  `~/.local/state/nvsql/nvsql.log`, never holds passwords, key presses or SQL.

## Work on it

```sh
just run         # run it from the source
just test        # skips the MySQL tests if there is no test database
just test-db     # start a throwaway MySQL in Docker, on port 3399
just test-all    # all tests; needs that database
just test-race   # the same with the race detector; needs a C compiler
just lint        # needs golangci-lint
```

GitHub runs the linter and `just test-race` for every pull request, on the oldest
Neovim we support and on a current one.

The core is pure: a function takes the state and an event, and returns the next
state and what to do. [CLAUDE.md](CLAUDE.md) explains the architecture and how
features are built.

## Licence

[MIT](LICENSE)
