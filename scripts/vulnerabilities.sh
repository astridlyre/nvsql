#!/usr/bin/env bash
# Looks for known vulnerabilities in what we use, Go itself included. It fails only if our
# code can get to one, on any of the systems that we build for.
set -euo pipefail
cd "$(dirname "$0")/.."
export CGO_ENABLED=0

# Build it for this machine; GOOS below is only for the code it looks at.
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
GOBIN=$work go install golang.org/x/vuln/cmd/govulncheck@v1.11.0

failed=0
for system in linux darwin; do
	echo "== $system"
	GOOS=$system "$work/govulncheck" ./... || failed=1
done
exit "$failed"
