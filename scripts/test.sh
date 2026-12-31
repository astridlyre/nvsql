#!/usr/bin/env bash
# Runs all tests, as CI does. The race detector makes tests up to ten times slower, so
# it watches only the packages that do several things at once. The pure ones can't race,
# and some of them measure how long something takes. A package that is new counts as
# pure until it is listed here.
#
# It needs a C compiler, in CC. Without NVSQL_REQUIRE_DB=1 it skips what needs MySQL or
# PostgreSQL.
set -euo pipefail
cd "$(dirname "$0")/.."

shell='/(cmd/nvsql|internal/(clipboard|files|history|keyring|logfile|mysql|nvim|postgres|secure|setup|sqlite|tui))$'
mapfile -t raced < <(go list ./... | grep -E "$shell")
mapfile -t pure < <(go list ./... | grep -vE "$shell")

failed=0
CGO_ENABLED=0 go test -count=1 "${pure[@]}" || failed=1
CGO_ENABLED=1 go test -race -count=1 "${raced[@]}" || failed=1
exit "$failed"
