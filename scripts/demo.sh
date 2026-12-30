#!/usr/bin/env bash
# Starts nvsql on an invented bookshop, with settings, queries and a history of its
# own, which are gone afterwards. Needs the server of `just test-db`.
#
#   scripts/demo.sh [light|dark|terminal] [mysql|postgres]
set -euo pipefail
cd "$(dirname "$0")/.."

usage() { echo "usage: $0 [light|dark|terminal] [mysql|postgres]" >&2 && exit 2; }
theme=${1:-dark} adapter=${2:-mysql}
case $theme in
light | dark | terminal) ;;
*) usage ;;
esac

# Each fill_ replaces the bookshop in the test server.
fill_mysql() {
	docker exec -i nvsql-test-mysql mysql --init-command="set session lock_wait_timeout = 10" \
		--default-character-set=utf8mb4 -uroot -pnvsql-test <scripts/demo/bookshop.sql
}
fill_postgres() {
	local psql=(docker exec -i nvsql-test-postgres psql --quiet --no-psqlrc --set=ON_ERROR_STOP=1)
	"${psql[@]}" --username=postgres --dbname=postgres <<-'SQL' &&
		set client_min_messages = warning;
		drop database if exists bookshop with (force);
		drop role if exists demo;
		create role demo login password 'demo';
		create database bookshop owner demo;
	SQL
		"${psql[@]}" --username=demo --dbname=bookshop <scripts/demo/bookshop-postgres.sql
}
case $adapter in
mysql) port=3399 hint="there is none, so just press enter" ;;
postgres) port=3398 hint="it is demo" ;;
*) usage ;;
esac

# A query that still runs on the bookshop keeps it from being replaced. Rather say so
# than wait for it.
problem=$("fill_$adapter" 2>&1 >/dev/null) || {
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
adapter = "$adapter"
host = "127.0.0.1"
port = $port
user = "demo"
database = "bookshop"
TOML

echo "It asks for a password: $hint."
[[ -z ${NVSQL_DEMO_STARTED:-} ]] || touch "$NVSQL_DEMO_STARTED" # for screenshots.sh
XDG_CONFIG_HOME=$home/config XDG_DATA_HOME=$home/data XDG_STATE_HOME=$home/state build/nvsql
