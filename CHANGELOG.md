# Changelog

What changes for people who use nvsql, newest first, in the form of
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/). Versions follow
[Semantic Versioning](https://semver.org). Before 1.0.0, a new minor version
(0.2.0) may change the config file, the keys, the command line or what a Neovim
config can rely on, and says so here. A patch (0.1.1) never does.

## [Unreleased]

### Fixed

- MySQL: if connecting or loading the names of tables took too long, the message could say
  "invalid connection" instead.

## [0.5.0] - 2026-12-31

### Changed

- **A server on another machine has to encrypt the connection.** `tls = "false"` works only for
  one on this machine, and `"preferred"` no longer goes without encryption elsewhere. If your
  server can't encrypt, connect [through a tunnel](https://github.com/astridlyre/nvsql/blob/v0.5.0/docs/connections.md#through-a-tunnel).
- PostgreSQL: with `tls = "true"`, `~/.postgresql/root.crt` and `PGSSLROOTCERT` no longer
  count. Name the file in `tls_ca`.
- Two connections whose names differ only in capitals are an error. On a Mac they shared
  their queries and history. If you rename one, rename its files in `~/.local/share/nvsql`
  and `~/.local/state/nvsql/history` too.
- The history leaves out more statements: those with a text and a word such as `token`,
  `api_key`, `private_key`, `passphrase` or `credentials`, and `copy … program` in PostgreSQL.
- Only you can read the files with your queries, and what Neovim keeps to undo them. Before,
  only their folder kept others out.

### Added

- MySQL: if a procedure gives more than one result, nvsql says how many it doesn't show.
- You can [check a download](https://github.com/astridlyre/nvsql/blob/v0.5.0/SECURITY.md#checking-a-download): GitHub signs which commit an
  archive was built from, and whoever builds that commit gets the same archive.
- `tls_ca` and `tls_server_name`, for servers whose certificate isn't signed by somebody your
  system trusts, or has another name.
- The sidebar says "Server not verified" if nobody has checked that a server on another
  machine is the right one. `tls = "true"` does.

### Fixed

- A terminal that stopped reading, for example behind a dead SSH connection, kept nvsql from
  ending: `kill` had no effect. It now saves your queries and the history, and goes.
- If your last changes can't be saved anywhere when nvsql ends, for example because the disk
  is full, it says so after the screen has closed. Before, they were gone without a word.
- MySQL: `ctrl+c` had no effect on a big result if the server had no room for a second
  connection. Connecting and loading the names of tables could hang if the network broke at
  a bad moment.
- PostgreSQL: nvsql could crash if a broken network changed the names it was loading.
- `g d` on a result whose connection couldn't be opened again now says that you aren't
  connected.
- If a folder of nvsql can't be written to, the message begins with the reason. Before, the
  path took all the space.

## [0.4.1] - 2026-12-30

### Fixed

- `enter` before the first statement of a line with several ran the last one of them. It
  runs the first now.
- A request that reached nvsql late, because Neovim was busy while you chose another
  connection, ran on the new connection. Now nothing runs or is saved, and nvsql says so.
- nvsql ran a statement again by itself, to count its rows or to export all of them, also
  if it called a function that may change something. Now it does so only if it knows all
  functions in it. Otherwise nothing is counted, and an export has the rows you see.
- `g enter` ran statements that call such a function (MySQL). It refuses now.
- Some changes ran without the question first: `explain analyse delete …` and
  `explain ("analyze") …` in PostgreSQL, and texts with backslashes on a MySQL server with
  `NO_BACKSLASH_ESCAPES`.
- Columns and parameters called `begin` or `end` confused nvsql about where a trigger or
  procedure ends.
- `delimiter` takes one word, maybe in quotes, as in the `mysql` client.
- PostgreSQL: after a statement failed only when it was committed, for example because of a
  deferred constraint, later statements showed the answers of others. If only a part of its
  rows had been read, the failure even counted as a success.
- MySQL: a procedure that fails after its first result showed that result, and no error.
- SQLite: the same for an `insert … returning` whose rows were not all read.
- When stopping or failing a statement makes the database roll back the whole transaction,
  nvsql says so. SQLite does that when you stop a change, and MySQL after a deadlock.
- MySQL: `ctrl+c` could cost the connection, if a firewall had forgotten an idle one that
  nvsql used to stop the query.
- An export could start while nvsql was still finding out where columns are from, or making a
  plan. In MySQL that cost the connection.
- PostgreSQL: `PGSERVICE` and other variables of the environment kept nvsql from connecting.
  Names load behind PgBouncer too.
- Closing the window while typing lost the text since the last `esc`, and what was still
  running didn't get into the history. Queries are now also saved every second while you type.
- Queries that can't be saved, for example in a read-only folder, were lost without a word.
  Now nvsql says so. A full disk no longer empties the file, and a read-only file is only
  replaced after `:w!`.
- If Neovim hangs, for example in an endless loop, there was no way to quit. After two seconds
  nvsql says so, and `ctrl+q` and `ctrl+w` work.
- A setup command could keep running if nvsql was killed, or if you pressed `ctrl+c` while it
  was quitting.
- Suggestions took seconds in long files: 11 seconds for each letter with 160 KB of SQL.
- Each key took 40 ms with 50,000 tables in the sidebar.
- `y c` crashed nvsql on rows without columns, such as those of `select from customers` in
  PostgreSQL.
- `ctrl+c` in the sidebar stops exports, plans and the search for a column's table too, as the
  message says.
- `g d` said that a column refers to nothing when the names weren't loaded yet.
- If the folder with your queries is a link, the cursor comes back to its old place, and a
  reconnect no longer closes the queries behind a file of your own.
- A number too big for the config file made nvsql ignore other settings. Now it is an error.
- The log starts anew when it has more than 1 MB. The one before stays as `nvsql.log.old`.
- After you had stopped a reconnect, nvsql no longer said that the open transaction was lost.

### Security

- A password is never sent in readable form over a connection that isn't encrypted, not even
  if the server asks for it. That includes the way MySQL's clients hide it with a key of
  the server, because anybody in between can send their own key. If you use MySQL with
  `tls = "false"`, connecting can fail now, and `tls = "preferred"` helps. The
  [documentation](https://github.com/astridlyre/nvsql/blob/v0.4.1/docs/connections.md#encryption)
  says more.
- The built-in Neovim config no longer lets the first or last lines of a file set options
  (`modeline`).
- What Neovim wrote before it stopped is shown without its control characters.
- SQLite is 3.54.1 instead of 3.49.2, which had a hole that a crafted statement could use
  (CVE-2025-6965).

## [0.4.0] - 2026-12-30

### Added

- PostgreSQL 15 and later: set `adapter = "postgres"` for a connection. Nearly
  all that works with MySQL works there too: running and stopping queries, mistakes,
  transactions, plans, exports, and following foreign keys.
  - The sidebar shows schemas with their tables, views, materialized views, functions and
    procedures.
  - Completion knows PostgreSQL's words, and puts quotes around names that need them, such
    as `"Order"`.
  - The editor has colours for PostgreSQL, also inside of functions.
- The status line says when a transaction has failed and needs a rollback (PostgreSQL). A
  `commit` that PostgreSQL answers with a rollback shows as a failure.
- A package for Arch Linux, to build with `makepkg`. It isn't in the AUR yet.

### Fixed

- Stopping a query right after starting it could go unnoticed by MySQL. After 5 seconds the
  connection was closed, and an open transaction with it.

## [0.3.0] - 2026-12-30

### Added

- `g d` also works in the results of your own queries (MySQL): on a value of a foreign
  key it goes to the row that the value refers to, whatever the column is called there.
- `f` filters the history and the saved queries: type a few letters, and only the lines
  that fit stay, the best first.
- Completion also finds names by a piece of them, such as `order_items` for `items` or
  `oi`, below those that start with it. Tables you used recently come first among equals.
- An export shows how far it is: a bar if the number of rows is known, otherwise the rows
  written so far.

### Fixed

- After following a relation from what `I` shows about a table, `esc` and `ctrl+o` lead back
  to that table instead of the sidebar.
- The menu left out names in small letters when you typed in capitals.

## [0.2.1] - 2026-12-29

0.2.0 was tagged without these notes and never released, so this has all that is new
since 0.1.0.

### Added

- `y J`, `y V` and `y M` in the results copy all rows as JSON, CSV or a Markdown
  table. If the result was cut off, a message says so.
- `y m` copies the row as a Markdown table.
- `?` searches backwards in the sidebar and the results.
- The keys of nvsql can be changed, under `[keys]` in the config file.
  `nvsql --example-keys` lists them all.
- The status line says what the connection is doing: asking the keyring, running
  the setup command, connecting, reconnecting, or how long until it tries again.
- Each part of the screen has a background of its own, and what `q` closes is
  tinted. Themes have three new roles for that: `panel`, `query` and `overlay`.
  Lines only separate the panes in themes without them, such as `terminal`.

### Changed

- `surface` is a little stronger in the light and the dark theme.
- `y V` copies all rows, not only the one you are on, with the column names above.

### Fixed

- A cancelled query or export stops at once. It used to go on with the rows that MySQL
  still sent, for up to several seconds.

## [0.1.0] - 2026-12-29

The first release. MySQL 8 and later works well, SQLite has the basics.

### Added

- A query editor that is a real Neovim, with a small config of its own or with
  yours. Queries are saved for each connection.
- Completion of names, joins and snippets, and `K` to describe a name.
- A sidebar with tables, views, procedures and events, their columns, indexes,
  relations, triggers and definitions.
- Results with search, whole rows, a jump from a foreign key to its row, copying,
  and export as JSON and CSV.
- Several statements at once, with an overview of what came of each.
- Query plans, estimated and measured, with notes on slow steps.
- Mistakes marked in the statement, where the database reports a place.
- A history of what ran, and saved queries.
- A question before a statement that may change something, and before leaving an
  open transaction.
- Connections through a tunnel, and reconnecting when one is lost.
- Passwords in the system's keyring.
- Light and dark themes, the terminal's own colours, or a theme file.
- Completion for bash, zsh and fish, and a manual page.

[0.5.0]: https://github.com/astridlyre/nvsql/releases/tag/v0.5.0
[0.4.1]: https://github.com/astridlyre/nvsql/releases/tag/v0.4.1
[0.4.0]: https://github.com/astridlyre/nvsql/releases/tag/v0.4.0
[0.3.0]: https://github.com/astridlyre/nvsql/releases/tag/v0.3.0
[0.2.1]: https://github.com/astridlyre/nvsql/releases/tag/v0.2.1
[0.1.0]: https://github.com/astridlyre/nvsql/releases/tag/v0.1.0
