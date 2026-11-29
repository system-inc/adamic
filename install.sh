#!/bin/sh
# install.sh installs the Adamic compiler from a GitHub release of system-inc/adamic.
#
# Read it before you run it. The default is two steps, download and then run:
#
#   curl -fsSLo install.sh https://raw.githubusercontent.com/system-inc/adamic/main/install.sh
#   sh install.sh
#
# and the convenience, once you trust it, is one line:
#
#   curl -fsSL https://raw.githubusercontent.com/system-inc/adamic/main/install.sh | sh
#
# `sh install.sh 0.7.4123` (or v0.7.4123) installs that release. `sh install.sh` installs the latest: it asks
# <releases>/latest which tag that is, from the redirect, and installs that tag as if it had been named, so both files
# come from one release even when a new one lands mid-install. It fetches the asset for this machine
# (adamic-darwin-arm64, adamic-linux-amd64 or adamic-linux-arm64) and the release's SHA256SUMS from
# <releases>/download/v<version>/ into temporary files under the install root, checks the asset's sha256 against its
# line, and only then runs it once to read its version, which must be the one asked for, moves it to
# <root>/<version>/adamic and points <bin>/adamic at it. A refusal at any step leaves an existing install and its link
# as they were. Older versions are kept, so a rollback is repointing the link: ln -sfn <root>/<version>/adamic
# <bin>/adamic.
#
# ADAMIC_RELEASES is where releases are read (default https://github.com/system-inc/adamic/releases), ADAMIC_INSTALL_ROOT
# the install root (default $HOME/.local/share/adamic), and ADAMIC_BIN the link's directory (default $HOME/.local/bin).
set -eu
# A CDPATH would make the cd below print the directory it found, into the path being read.
unset CDPATH

say() { printf 'adamic install: %s\n' "$*"; }
fail() {
	printf 'adamic install: %s\n' "$*" >&2
	exit 1
}
usage() {
	printf '%s\n' "usage: sh install.sh              installs the latest release" \
		"       sh install.sh 0.7.<block>  installs that release (v0.7.<block> is the same)" >&2
	exit 2
}

# isVersion holds for <digits>.<digits>.<digits> and nothing else.
isVersion() {
	case $1 in
	'' | *[!0-9.]* | .* | *. | *..*) return 1 ;;
	esac
	versionRest=${1#*.}
	[ "$versionRest" != "$1" ] || return 1
	versionLast=${versionRest#*.}
	[ "$versionLast" != "$versionRest" ] || return 1
	case $versionLast in
	*.*) return 1 ;;
	esac
}

wanted=
case $# in
0) ;;
1)
	wanted=${1#v}
	isVersion "$wanted" || usage
	;;
*) usage ;;
esac

case $(uname -s) in
Darwin) os=darwin ;;
Linux) os=linux ;;
*) fail "there is no release for $(uname -s); releases are built for macOS and Linux" ;;
esac
case $(uname -m) in
arm64 | aarch64) arch=arm64 ;;
x86_64 | amd64) arch=amd64 ;;
*) fail "there is no release for the $(uname -m) processor; releases are built for arm64 and amd64" ;;
esac
asset=adamic-$os-$arch
case $asset in
adamic-darwin-arm64 | adamic-linux-amd64 | adamic-linux-arm64) ;;
*) fail "there is no release for $os $arch; releases carry adamic-darwin-arm64, adamic-linux-amd64 and adamic-linux-arm64" ;;
esac

releases=${ADAMIC_RELEASES:-https://github.com/system-inc/adamic/releases}
releases=${releases%/}
root=${ADAMIC_INSTALL_ROOT:-${HOME:?is unset, so name ADAMIC_INSTALL_ROOT and ADAMIC_BIN}/.local/share/adamic}
bin=${ADAMIC_BIN:-${HOME:?is unset, so name ADAMIC_INSTALL_ROOT and ADAMIC_BIN}/.local/bin}

command -v curl > /dev/null 2>&1 || fail "install.sh needs curl on the PATH"
if command -v shasum > /dev/null 2>&1; then
	digestOf() { shasum -a 256 < "$1" | awk '{ print $1 }'; }
elif command -v sha256sum > /dev/null 2>&1; then
	digestOf() { sha256sum < "$1" | awk '{ print $1 }'; }
else
	fail "install.sh needs shasum or sha256sum on the PATH to check the download"
fi

# Latest is a tag read once, from <releases>/latest's redirect to <releases>/tag/v<version>: two downloads from
# latest/download/ could straddle a release landing between them and fail their own checksum.
if [ -n "$wanted" ]; then
	asked="asked for $wanted"
else
	latest=$(curl --fail --silent --show-error --output /dev/null --write-out '%{redirect_url}' "$releases/latest") ||
		fail "could not ask $releases/latest which release is the latest"
	tag=${latest##*/}
	case $tag in
	v*) isVersion "${tag#v}" || tag= ;;
	*) tag= ;;
	esac
	[ -n "$tag" ] || fail "$releases/latest points at '$latest', whose last segment isn't a release tag (v<digits>.<digits>.<digits>)"
	wanted=${tag#v}
	asked="the latest release is $tag"
fi
base=$releases/download/v$wanted

mkdir -p "$root" "$bin" || fail "could not make $root and $bin"
# Absolute, so the link names its target from anywhere, and spelled as the caller spells it.
root=$(cd "$root" && pwd)
bin=$(cd "$bin" && pwd)
link=$bin/adamic
# Only a link is replaced. A file or a directory at the link's name is someone's, an older hand install say, and is
# left as it is, as `adamic upgrade` leaves it, before anything is downloaded.
if [ -e "$link" ] && [ ! -L "$link" ]; then
	fail "$link is a file or directory, not a link, so it is left as it is and nothing was installed; move it, or name another ADAMIC_BIN"
fi

# Each install downloads to files of its own, so installs running at once never share one, and every exit removes them.
assetTemporary=
sumsTemporary=
linkTemporary=
cleanup() {
	[ -z "$assetTemporary" ] || rm -f "$assetTemporary"
	[ -z "$sumsTemporary" ] || rm -f "$sumsTemporary"
	[ -z "$linkTemporary" ] || rm -f "$linkTemporary"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
sumsTemporary=$(mktemp "$root/.download-sums.XXXXXX")
assetTemporary=$(mktemp "$root/.download-asset.XXXXXX")

# --fail keeps an HTTP error page from being saved as the asset, and a redirect may only go to https.
fetch() {
	curl --fail --silent --show-error --location --proto-redir =https --output "$2" "$base/$1" ||
		fail "could not fetch $base/$1"
}
fetch SHA256SUMS "$sumsTemporary"
fetch "$asset" "$assetTemporary"

# A line is `<sha256>  <name>`, or `<sha256> *<name>` from a checksum written in binary mode.
expected=$(awk -v name="$asset" '$2 == name || $2 == "*" name { print tolower($1); exit }' "$sumsTemporary")
[ -n "$expected" ] || fail "SHA256SUMS has no line for $asset, so the download can't be checked; nothing was installed"
actual=$(digestOf "$assetTemporary")
[ "$actual" = "$expected" ] ||
	fail "sha256 mismatch for $asset: SHA256SUMS says $expected, the download is $actual; nothing was installed"

# Checked, so it may run: once, to say which version it is.
chmod 0755 "$assetTemporary"
version=$("$assetTemporary" --version 2> /dev/null | awk 'NR == 1 { print $2 }') || version=
isVersion "$version" || fail "the checked $asset's --version doesn't name a version (read '$version'); nothing was installed"
[ "$version" = "$wanted" ] || fail "$asked, but the release's $asset says it is $version; nothing was installed"

# The temporary file is under the root, so the move is a rename on one filesystem and the binary appears whole.
mkdir -p "$root/$version"
mv -f "$assetTemporary" "$root/$version/adamic"
assetTemporary=
# The new link is made beside the old and renamed over it, so a mind running adamic mid-install finds one or the other,
# never no link.
linkTemporary=$bin/.adamic-link.$$
rm -f "$linkTemporary"
ln -s "$root/$version/adamic" "$linkTemporary"
mv -f "$linkTemporary" "$link"
linkTemporary=

say "fetched $asset from $base, sha256 $actual"
say "installed adamic $version at $root/$version/adamic"
say "$link -> $root/$version/adamic"
case :${PATH:-}: in
*:"$bin":*) ;;
*) say "$bin isn't on your PATH; add it, for example: export PATH=\"$bin:\$PATH\"" ;;
esac
if ! command -v clang > /dev/null 2>&1; then
	if [ "$os" = darwin ]; then
		say "adamic build needs clang on the PATH, and there is none; run xcode-select --install"
	else
		say "adamic build needs clang on the PATH, and there is none; install your distribution's clang"
	fi
fi
