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
name = "notes"
adapter = "sqlite"
file = "~/notes.db"
```

A password never goes into this file. `nvsql password set local` puts it into your
system's keyring, and `nvsql password delete local` removes it. Without one there, nvsql
asks each time you start it.

There is one connection at a time. `-` in the sidebar leads to the list to choose
another, and the open one stays open until you do. `X` disconnects.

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
