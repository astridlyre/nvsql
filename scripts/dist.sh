#!/usr/bin/env bash
# Builds what a release consists of into dist/: an archive for each system, their
# checksums, and the notes from the changelog. The version is the git tag.
set -euo pipefail
cd "$(dirname "$0")/.."
export CGO_ENABLED=0

targets=(linux/amd64 linux/arm64 darwin/amd64 darwin/arm64)

rm -rf dist
mkdir dist
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# Go writes the tag into the program, so the program knows its version best.
go build -trimpath -o "$work/nvsql" ./cmd/nvsql
version=$("$work/nvsql" --version)
version=${version#nvsql }

# The licences of what is inside ask to be passed on.
licences() {
	local go_licence module dir file
	for go_licence in "$(go env GOROOT)/LICENSE" /usr/share/licenses/go/LICENSE; do
		[[ -f $go_licence ]] && break
	done
	printf '==== Go ====\n\n'
	cat "$go_licence"
	go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}{{"\t"}}{{.Dir}}{{end}}{{end}}' ./cmd/nvsql |
		sort -u | while IFS=$'\t' read -r module dir; do
		for file in "$dir"/LICEN[SC]E* "$dir"/COPYING* "$dir"/NOTICE*; do
			[[ -f $file ]] || continue
			printf '\n==== %s: %s ====\n\n' "$module" "${file##*/}"
			cat "$file"
			: >"$work/found"
		done
		[[ -f $work/found ]] || { echo "no licence for $module" >&2 && exit 1; }
		rm "$work/found"
	done
}

for target in "${targets[@]}"; do
	export GOOS=${target%/*} GOARCH=${target#*/}
	name=nvsql-$version-$GOOS-$GOARCH
	mkdir "$work/$name"
	go build -trimpath -ldflags '-s -w' -o "$work/$name/" ./cmd/nvsql
	"$work/nvsql" --man >"$work/$name/nvsql.1"
	licences >"$work/$name/THIRD-PARTY-LICENSES"
	cp LICENSE README.md CHANGELOG.md "$work/$name/"
	tar --create --gzip --owner=0 --group=0 --numeric-owner --mode=u=rwX,go=rX \
		--file "dist/$name.tar.gz" --directory "$work" "$name"
done
(cd dist && sha256sum ./*.tar.gz | sed 's# \./# #' >SHA256SUMS)

# The part of the changelog below the heading of this version.
awk -v heading="## [${version#v}]" '
	index($0, heading) == 1 { inside = 1; next }
	/^## / { inside = 0 }
	inside' CHANGELOG.md >dist/notes.md

echo "$version"
