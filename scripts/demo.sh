#!/usr/bin/env bash
# Starts nvsql on an invented bookshop, with settings, queries and a history of its
# own, which are gone afterwards. Needs the server of `just test-db`.
#
#   scripts/demo.sh [light|dark|terminal]
set -euo pipefail
cd "$(dirname "$0")/.."

theme=${1:-dark}
case $theme in
light | dark | terminal) ;;
*) echo "usage: $0 [light|dark|terminal]" >&2 && exit 2 ;;
esac

# A query that still runs on the bookshop keeps it from being replaced. Rather say so
# than wait for it.
problem=$(docker exec -i nvsql-test-mysql mysql --init-command="set session lock_wait_timeout = 10" \
	--default-character-set=utf8mb4 -uroot -pnvsql-test <scripts/demo/bookshop.sql 2>&1 >/dev/null) || {
	echo "Can't fill the database: ${problem##*$'\n'}" >&2
	echo "Is the server there? just test-db starts it, and needs a few seconds." >&2
	echo "If it waited for a lock, another query is in the way: just test-db-stop, then just test-db." >&2
	exit 1
}
CGO_ENABLED=0 go build -o build/ ./cmd/nvsql

home=$(mktemp -d)
trap 'rm -rf "$home"' EXIT
mkdir -p "$home/config/nvsql" "$home/data/nvsql/queries"
cp scripts/demo/queries.sql "$home/data/nvsql/queries/bookshop.sql"
cp -R scripts/demo/saved "$home/data/nvsql/saved"
cat >"$home/config/nvsql/config.toml" <<TOML
theme = "$theme"

[[connections]]
name = "bookshop"
adapter = "mysql"
host = "127.0.0.1"
port = 3399
user = "demo"
database = "bookshop"
TOML

echo "It asks for a password: there is none, so just press enter."
[[ -z ${NVSQL_DEMO_STARTED:-} ]] || touch "$NVSQL_DEMO_STARTED" # for screenshots.sh
XDG_CONFIG_HOME=$home/config XDG_DATA_HOME=$home/data XDG_STATE_HOME=$home/state build/nvsql
