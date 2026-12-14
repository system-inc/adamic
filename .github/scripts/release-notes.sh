#!/bin/bash
# Prints a release's notes: how to install it, what it needs on the machine, and how to check the bytes. They are
# written from the version and commit alone, so nothing of the machine that ran the release, no box, path, token or
# log line, ever reaches the public page.
#
#     release-notes.sh <version> <commit>
set -euo pipefail
if [ "$#" -ne 2 ]; then
	echo "usage: release-notes.sh <version> <commit>" >&2
	exit 2
fi
version=$1
commit=$2
case $version in
	'' | *[!0-9.]*)
		echo "release-notes.sh: $version isn't a version" >&2
		exit 2
		;;
esac
case $commit in
	*[!0-9a-f]*)
		echo "release-notes.sh: $commit isn't a commit" >&2
		exit 2
		;;
esac
[ "${#commit}" -eq 40 ] || {
	echo "release-notes.sh: $commit isn't 40 hex" >&2
	exit 2
}

cat << NOTES
adamic $version, the compiler for Adamic: TypeScript whose types are proven, compiled native through C and clang, with
no garbage collector. Built from \`$commit\`.

## Install

From npm, on macOS arm64, Linux x64 or Linux arm64:

\`\`\`sh
npm install -g adamic@$version
adamic --version
\`\`\`

The first line should read \`adamic $version ($commit)\`. npm keeps an adamic it installed, so upgrade it with
\`npm install -g adamic@latest\`.

Or download the binary for your platform and \`SHA256SUMS\` below, and check one against the other before you run it:

\`\`\`sh
curl -fLO https://github.com/system-inc/adamic/releases/download/v$version/adamic-darwin-arm64
curl -fLO https://github.com/system-inc/adamic/releases/download/v$version/SHA256SUMS
shasum -a 256 -c --ignore-missing SHA256SUMS
chmod +x adamic-darwin-arm64
\`\`\`

Use \`adamic-linux-amd64\` or \`adamic-linux-arm64\` on Linux, and \`sha256sum -c --ignore-missing SHA256SUMS\` where
\`shasum\` isn't installed.

## What it needs

\`adamic build\` hands its C to clang, so it needs clang and an archiver: the Xcode Command Line Tools on macOS
(\`xcode-select --install\`), or your distribution's \`clang\` package on Linux, with \`lld\`, which links every build
there. \`adamic build\` names a missing one and how to install it. The C is compiled with \`-Werror\`, and the release
is proven with current clangs; a much older clang may refuse it. \`adamic types\`, \`c\` and \`js\` need nothing else.

## Verify

The npm packages carry these same bytes, and the launcher checks the binary against this release's sums before it runs
it. Every file is attested: \`gh attestation verify <file> --repo system-inc/adamic\`. The build is reproducible, and
two machines built this release and agreed byte for byte; rebuild it from the commit with the Go its go.mod names:

\`\`\`sh
git clone https://github.com/system-inc/adamic && cd adamic
git checkout $commit && git submodule update --init --recursive --depth 1
sh go/release/build.sh $version $commit out
\`\`\`
NOTES
