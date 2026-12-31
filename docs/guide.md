# Guide

How nvsql behaves, one topic at a time. The keys are in [keys.md](keys.md).

## Running statements

Nothing changes in your database unless you run it, but what you run is real:
there is no undo. nvsql asks before anything but `SELECT`, `SHOW` and the like.
To turn that off, put `prompt_for_mutations = false` at the top of the config.

To run several statements, select them and press `enter`: `vip` takes the block
you are in, `ggVG` the whole file. They run one after the other, up to the first
that fails. Then you see a list of what came of each, where `enter` shows its
rows and `esc` leads back.

While a transaction is open the status line says `◆ in transaction`. Quitting or
choosing another connection would roll it back, so nvsql asks before it does.

PostgreSQL refuses everything in a transaction after a mistake, or after you stop a
statement with `ctrl+c`. The status line then says `◆ transaction failed, rollback needed`.
`rollback` ends it, and `rollback to savepoint …` goes back to a savepoint if you made one.
What nvsql does by itself, such as counting rows, never makes your transaction fail.

## In the editor

![The menu after "join orders o on" offers the whole condition first, then columns](images/menu.png)

This is what the built-in config does. [neovim.md](neovim.md) says how to get it with your
own.

- The menu offers what can follow: tables, columns, and the words of statements
  such as `show create table`. `ctrl+y` accepts the selected one.
- A piece of a name is enough: `items` also finds `order_items`, and so does `oi`. Names
  that start with what you typed stay on top. Among names that fit equally well, the
  tables you used last come first, as your [history](#history) knows them.
- After `insert into`, `update`, `delete from` and `create table` it also offers a
  snippet, above the names and again after a space. `ctrl+j` goes to the next
  field and `ctrl+k` back, as do `Tab` and `shift+Tab`. A field you leave empty,
  like `<email>`, makes the database refuse the statement.
- PostgreSQL reads names without quotes in small letters, so names with capitals get
  quotes: `ord` becomes `"Order"`. After `on conflict` there is `excluded.`, after `::` come
  the types, and names complete inside `$$ … $$` of a function too.
- Brackets and quotes come in pairs. Typing the closing one goes over it,
  backspace removes an empty pair, and Enter between brackets opens a line. After
  a letter, before a word or inside a string you get only what you type.
- `gq` formats SQL with [sql-formatter](https://github.com/sql-formatter-org/sql-formatter)
  (`npm install -g sql-formatter`): `gqip` does the paragraph under the
  cursor. If it can't, your text stays as it is. Its settings go into
  `~/.config/nvsql/sql-formatter.json`. Without that file, a `.sql-formatter.json` in
  the folder you start nvsql from, or above it, counts. `language` is ignored in
  both: that depends on the connection.
- Undo works across restarts. So what you delete from your queries stays on disk,
  in `~/.local/state/nvim/undo`.
- `K` on a table, an alias or a column shows its columns and types. Press `K` again
  to go into the window, and `q` to close it.

## Mistakes

When a statement fails, the results show the whole message. In the editor the place
is underlined, with a short message behind the line:

![The column titel is underlined, and "Unknown column" stands behind the line](images/mistake.png)

`ctrl+j` and `ctrl+k` in normal mode jump there, and so do Neovim's own `]d` and
`[d`. The mark goes away when you change those lines or run something else. If the
database doesn't say enough to be sure of the place, only the message shows, at
the start of the statement.

## Results

nvsql shows the first 1,000 rows of a result, and counts the rest if that takes
less than 10 seconds. To turn the counting off, put `count_rows = false` at the
top of the config, or in a single connection.

`enter` shows a whole row, with long texts in full and JSON laid out.

![One customer, with a line for each column and the JSON of the preferences laid out](images/row.png)

Copying uses `wl-copy`, `xclip`, `xsel` or `pbcopy`. Without one, for example
over SSH, nvsql asks your terminal, and not every terminal allows that.

An export has all rows. To get them it runs the statement again, but never one
that may change something, or that calls a function nvsql doesn't know: then you get the
rows you see, and the prompt says so. The heading of the results
shows how far it is: a bar if the rows have been counted, otherwise how many are written.

![The heading of the results shows a bar and a percentage while rows are exported](images/exporting.png)

## Relations between tables

`i` on a table in the sidebar shows its indexes, the tables it refers to, those that
refer to it, and its triggers. The focus stays, so `j` and `i` skim one table after the
other. `I` does the same and takes you to that list, where `enter` on a relation goes on
to that table, and on a trigger opens its definition. `esc` or `ctrl+o` leads back, one
table at a time, and from the first to the sidebar.

![The indexes of the table books, and its relations to authors and order_items](images/relations.png)

## From a value to its row

`g d` on a value of a foreign key shows the row it refers to. It works in the rows of a
table, opened with `p`, and in the results of your own queries. From there you can go on,
and each `esc` leads one step back. The status line shows `g d` where it leads somewhere;
in your own results that is a guess by name until you press it.

In your own results, nvsql asks the database which table a column is really from, so joins,
`group by` and other names are no problem. The query doesn't run again for that, though
MySQL may work out parts of it to answer. When it can't be sure, it says so and goes nowhere:

- The value was worked out, such as a sum, or is from a `union`.
- The key has several columns, and not all of them are in the result.
- The query calls a function that nvsql doesn't know, which may change something
  (MySQL).
- You have used `create`, `alter`, `drop`, `rename` or `use` since; in PostgreSQL also `set`
  or the end of a transaction. Run the query again first.

SQLite can't tell yet, so there `g d` only works in the rows of a table. PostgreSQL doesn't
tell two uses of a table in one statement apart, so a key of several columns leads nowhere
then.

## Query plans

![A plan as a tree of steps, with the estimated rows and cost of each](images/plan-dark.png)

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

The last two need `g enter`. A note is a hint, not a mistake: reading a whole
table is right if you want all of it. SQLite doesn't tell how big a table is, so
there every scan of one gets a note.

Nothing is changed. But to make a plan, MySQL may already work out small
subqueries, so it can take a moment.

PostgreSQL names its steps as `psql` does. `rows` is what a step's filter leaves, while the
notes count what it had to read. That comes from the table's statistics, so after loading
a lot of rows, run `analyze`.

`g enter` does run the statement, but shows how each step went instead of the
rows. This takes as long as running it. Compare `expected` with `rows`: where they
are far apart, the database planned with wrong numbers. Both are for one loop,
while `ms` is the time of all loops, with that of the steps below. The time in the
heading is that of the whole statement. Statements that may change something are
refused, and SQLite can't do this.

In PostgreSQL several processes can share a step: each counts as a loop, and `ms` is about
the time that passed, not the sum. Functions may only read there, and what they do to
temporary tables is undone.

## History

`g l` lists what you ran on this connection, also in earlier sessions. `enter`
puts a statement below your queries and doesn't run it; `P` does so with everything
that ran together. `/` searches, and [`f` filters](#filtering-a-list).

The history is in `~/.local/state/nvsql/history`, where only you can read it. A
statement that may contain a password is left out: one with a text in it and a word such as
`password`, `token`, `secret`, `api_key` or `private_key`. Other values in your SQL are
kept: `history = false` turns it off, at the top of the config or for a single
connection. What is already there stays until you delete the file.

## Saved queries

`:NvsqlSave top customers` keeps the statement under the cursor under that name, and
`:'<,'>NvsqlSave` the lines you selected. In the history, `s` does so. `g s` lists
what you saved for this connection: `enter` puts a copy below your queries, `s`
saves it under another name and `D` deletes it. To change one, save it again under
the same name. [`f` filters](#filtering-a-list) here too.

They are ordinary files in `~/.local/share/nvsql/saved`, so you can add, edit and
rename them there. nvsql leaves nothing out of them, passwords included.

## Filtering a list

![The saved queries, filtered by "cust"](images/filter.png)

In the history and the saved queries, `f` and a few letters leave only the lines that
fit, the best first:

| Type       | It finds                                                                |
| ---------- | ----------------------------------------------------------------------- |
| `cust`     | `customers` before `old_customers`                                      |
| `cust sel` | lines with both, in any order                                           |
| `oi`       | `order_items`: the first letters of the parts of a name                 |
| `Cust`     | only with that capital                                                  |

It looks at the statement, its outcome and the database, or at the name and the text of
a saved query. Of lines that fit equally well, the history shows the latest first.
`down` and `up` move while you type. `enter` goes to the list, where all keys work on
what is left. There, `f` lets you go on typing (`ctrl+u` starts anew), and `esc` shows
everything again, with the same line selected.

## Large servers

On a server with more than 200,000 columns not all tables are listed, and the
sidebar says so. Your current database or schema comes first: choose another one with
`use`, or `set search_path` in PostgreSQL, to see its tables.

## Files

Your queries are in `~/.local/share/nvsql/queries`. The log, in
`~/.local/state/nvsql/nvsql.log`, never holds passwords, key presses or SQL.
