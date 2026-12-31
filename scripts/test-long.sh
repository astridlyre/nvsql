#!/usr/bin/env bash
# Runs the tests that do random things for longer than CI does, and with new seeds: before a
# release, for example.
#
#   test-long.sh [time for the random tests] [time for each fuzz target]
#
# A test that fails says which seed it was: NVSQL_SEED=7 go test ./internal/ui -run Whole
# repeats that. A fuzz target keeps what broke it in testdata/fuzz, to be committed with the
# fix. It needs the test databases.
set -euo pipefail
cd "$(dirname "$0")/.."
export CGO_ENABLED=0 NVSQL_REQUIRE_DB=1
long=${1:-5m} each=${2:-30s}
echo "Random tests for $long, all at once and without a word, then each fuzz target for $each."

failed=0
mapfile -t random < <(grep -rl --include='*.go' 'testkit\.Seeds(' internal | xargs -n1 dirname | sort -u)
pids=()
for package in "${random[@]}"; do
	case $package in
	internal/db/dbtest) # its tests run in those of the adapters
		for adapter in mysql postgres; do
			NVSQL_ROUNDS=$long go test -count=1 -timeout 0 "./internal/$adapter" -run 'TestContract/bad_lines' &
			pids+=($!)
		done
		;;
	*)
		mapfile -t tests < <(grep -h -B400 'testkit\.Seeds(' "$package"/*_test.go | grep -o '^func Test[A-Za-z]*' | sed 's/func //' | sort -u)
		NVSQL_ROUNDS=$long go test -count=1 -timeout 0 "./$package" -run "^($(IFS='|' && echo "${tests[*]}"))\$" &
		pids+=($!)
		;;
	esac
done
for pid in "${pids[@]}"; do wait "$pid" || failed=1; done

while read -r package target; do
	echo "== $package $target"
	go test "./$package" -run '^$' -fuzz "^$target\$" -fuzztime "$each" || failed=1
done < <(grep -r --include='*_test.go' '^func Fuzz' internal | sed -E 's#^(.*)/[^/]*_test.go:func (Fuzz[A-Za-z]*).*#\1 \2#')
exit "$failed"
