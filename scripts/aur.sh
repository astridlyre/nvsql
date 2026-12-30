#!/usr/bin/env bash
# Prepares the package for Arch Linux, once a release is published.
#
#   scripts/aur.sh update [version]   writes the version and its checksums into
#                                     packaging/aur/PKGBUILD; the default is the last tag
#   scripts/aur.sh commit             puts that PKGBUILD into a clone of the AUR's
#                                     repository, and says how to push it
#
# commit needs makepkg, and an account at the AUR with your SSH key.
set -euo pipefail
cd "$(dirname "$0")/.."

pkgbuild=packaging/aur/PKGBUILD
releases=https://github.com/astridlyre/nvsql/releases/download
aur=${AUR:-ssh://aur@aur.archlinux.org/nvsql-bin.git}

fail() { echo "$*" >&2 && exit 1; }

# of prints a variable of the PKGBUILD.
of() { sed -n "s/^$1=//p" "$pkgbuild"; }

update() {
	local version=${1:-$(git describe --tags --abbrev=0)} sums amd64 arm64 pkgrel
	version=${version#v}
	[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "$version is no version for a package. It looks like 0.3.0."
	sums=$(curl --fail --silent --show-error --location "$releases/v$version/SHA256SUMS") ||
		fail "There is no release v$version, or GitHub doesn't answer."
	sum() { awk -v name="nvsql-v$version-linux-$1.tar.gz" '$2 == name && $1 ~ /^[0-9a-f]{64}$/ { print $1 }' <<<"$sums"; }
	amd64=$(sum amd64) arm64=$(sum arm64)
	[[ -n $amd64 && -n $arm64 ]] || fail "The checksums of v$version lack an archive for Linux."

	# A change of the package alone has the same version and another pkgrel, set by hand.
	pkgrel=1
	[[ $(of pkgver) != "$version" ]] || pkgrel=$(of pkgrel)
	sed -i \
		-e "s/^pkgver=.*/pkgver=$version/" \
		-e "s/^pkgrel=.*/pkgrel=$pkgrel/" \
		-e "s/^sha256sums_x86_64=.*/sha256sums_x86_64=('$amd64')/" \
		-e "s/^sha256sums_aarch64=.*/sha256sums_aarch64=('$arm64')/" "$pkgbuild"
	echo "$pkgbuild is for $version-$pkgrel. To try it: cd packaging/aur && makepkg --syncdeps --install"
}

commit() {
	local clone=build/aur version
	version=$(of pkgver)-$(of pkgrel)
	rm -rf "$clone"
	git clone --quiet "$aur" "$clone"
	cp "$pkgbuild" "$clone/"
	(cd "$clone" && makepkg --printsrcinfo >.SRCINFO)
	git -C "$clone" add PKGBUILD .SRCINFO
	! git -C "$clone" diff --cached --quiet || fail "The AUR has $version already."
	git -C "$clone" diff --cached
	git -C "$clone" commit --quiet --message "$version"
	echo "If that looks right: git -C $clone push origin HEAD:master"
}

case ${1:-} in
update) update "${2:-}" ;;
commit) commit ;;
*) awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0" >&2 && exit 2 ;;
esac
