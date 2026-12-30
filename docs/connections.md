# Connections

A connection is a block in `~/.config/nvsql/config.toml`. `nvsql --example-config` prints
a file with every setting.

```toml
[[connections]]
name = "local"
adapter = "mysql"
host = "127.0.0.1"
port = 3306
user = "app"
database = "shop"

[[connections]]
name = "warehouse"
adapter = "postgres"
host = "127.0.0.1"
port = 5432
user = "app"
database = "warehouse"

[[connections]]
name = "notes"
adapter = "sqlite"
file = "~/notes.db"
```

A password never goes into this file. `nvsql password set local` puts it into your
system's keyring, and `nvsql password delete local` removes it. Without one there, nvsql
asks each time you start it.

There is one connection at a time. `-` in the sidebar leads to the list to choose
another, and the open one stays open until you do. `X` disconnects.

## Databases

Nearly everything works with each of them. These are the differences:

| | MySQL 8 | PostgreSQL 15 | SQLite |
| --- | --- | --- | --- |
| `g K` shows the plan of a statement | yes | yes | yes, without numbers |
| `g enter` runs it and measures the steps | from 8.0.18 | yes | no |
| `g d` goes to the row a value refers to, in the rows of a table | yes | yes | yes |
| `g d` in the results of your own queries | yes | yes | no |
| `s` shows how a table was created | in its own words | written by nvsql | in its own words |
| Colours in the query editor | Vim's | nvsql's own | Vim's |

## Encryption

`tls` says how to talk to MySQL and PostgreSQL:

| `tls` | Encrypted | Checks that it is the right server |
| --- | --- | --- |
| `"preferred"` | if the server can | no |
| `"skip-verify"` | always | no |
| `"true"` | always | yes, by its certificate |
| `"false"` | never | no |

Without encryption, nvsql proves that it knows your password but never sends the password
itself. If the server insists, nvsql doesn't connect and says that the password wasn't sent:

- MySQL insists when it hasn't seen you since it started, and when the password is wrong.
  Use `"preferred"` or better: MySQL encrypts unless somebody turned that off.
- PostgreSQL insists if `pg_hba.conf` says `password` or `ldap`, for example. Turn on `ssl`
  there, or use `scram-sha-256`.
- This is also so on your own machine, because a port there can be a tunnel to another.
  Only a socket is an exception.

Only `"true"` keeps out somebody who pretends to be the server. Use it for a server on
the internet.

## PostgreSQL

nvsql needs PostgreSQL 15 or later.

- PostgreSQL keeps databases apart, so each one needs a connection of its own. Without
  `database`, you get the one named like the user.
- To use a socket on the same machine, set `host` to its folder, such as
  `"/run/postgresql"`. There, `tls` changes nothing.
- nvsql doesn't look at `~/.pgpass` or at variables such as `PGHOST` and `PGPASSWORD`.
- The sidebar shows the first schema of your `search_path`, and the rest under "Other
  schemas". Partitions are left out, as their table is there, and so are the functions of
  extensions. What you create in a transaction shows up after the `commit`.
- PostgreSQL keeps no `create table` statement. `s` writes one from what the catalog says,
  and a comment at its top names what is left out.
- To look things up while a query runs, nvsql opens a second connection, called
  `nvsql names` in `pg_stat_activity`.
- `COPY … FROM stdin` and `COPY … TO stdout` need `psql`. To write a result to a file,
  [export it](guide.md).

## Through a tunnel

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

## When a connection is lost

nvsql notices within about half a minute, or when you run a query. Your next query
connects again. To connect again at once, set `auto_reconnect = true`, at the top
of the config or for one connection.

A new session has none of the old one's transactions, temporary tables or
variables. That's why nvsql never repeats a query that was cut off. A statement
that may change something doesn't reconnect and run in one go either: press
`enter` again once you are connected.
