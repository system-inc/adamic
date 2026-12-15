#!/bin/bash
# Prints a release's notes: how to install it, what it needs on the machine, and how to check the bytes. They are
# written from the version and commit alone, so nothing of the machine that ran the release, no box, path, token or
# log line, ever reaches the public page.
#
#     release-notes.sh <version> <commit> [<last release's tag>]
#
# Given the last release's tag, run in a checkout holding the history between it and the commit, the notes list each
# pull request merged since, by its number and title: the merge commits on the commit's first-parent line, whose
# subjects GitHub writes as `Merge pull request #<number> from ...` with the pull request's title as the body's first
# line. Those are public already, on the pull request itself; no other commit's subject is read.
set -euo pipefail
if [ "$#" -ne 2 ] && [ "$#" -ne 3 ]; then
	echo "usage: release-notes.sh <version> <commit> [<last release's tag>]" >&2
	exit 2
fi
version=$1
commit=$2
since=${3:-}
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
case $since in
	'') ;;
	v[0-9]*.[0-9]*.[0-9]*)
		case ${since#v} in
			*[!0-9.]*)
				echo "release-notes.sh: $since isn't a release's tag" >&2
				exit 2
				;;
		esac
		;;
	*)
		echo "release-notes.sh: $since isn't a release's tag" >&2
		exit 2
		;;
esac

cat << NOTES
adamic $version, the compiler for Adamic: TypeScript whose types are proven, compiled native through C and clang, with
no garbage collector. Built from \`$commit\`.
NOTES

if [ -n "$since" ]; then
	merged=""
	for merge in $(git log --first-parent --format=%H "$since..$commit"); do
		subject=$(git log -1 --format=%s "$merge")
		case $subject in
			"Merge pull request #"*" from "*) ;;
			*) continue ;;
		esac
		number=${subject#Merge pull request #}
		number=${number%% *}
		title=$(git log -1 --format=%b "$merge" | sed -n '/./{p;q;}')
		merged="$merged- ${title:-$subject} (#$number)"$'\n'
	done
	if [ -n "$merged" ]; then
		printf '\n## Merged since %s\n\n%s' "$since" "$merged"
	fi
fi

cat << NOTES

## Install

From npm, on macOS arm64 or x64, Linux x64 or Linux arm64:

\`\`\`sh
npm install -g @system-inc/adamic@$version
adamic --version
\`\`\`

The first line should read \`adamic $version ($commit)\`. npm keeps an adamic it installed, so upgrade it with
\`npm install -g @system-inc/adamic@latest\`. The unscoped \`adamic\` package installs the same release, through
\`@system-inc/adamic\`. If \`adamic --version\` still names an older release, another adamic comes first on your
\`PATH\`: \`which -a adamic\` lists every one, in the order your shell tries them.

Or download the binary for your platform and \`SHA256SUMS\` below, and check one against the other before you run it:

\`\`\`sh
curl -fLO https://github.com/system-inc/adamic/releases/download/v$version/adamic-darwin-arm64
curl -fLO https://github.com/system-inc/adamic/releases/download/v$version/SHA256SUMS
shasum -a 256 -c --ignore-missing SHA256SUMS
chmod +x adamic-darwin-arm64
\`\`\`

Use \`adamic-darwin-amd64\` on an Intel Mac, \`adamic-linux-amd64\` or \`adamic-linux-arm64\` on Linux, and
\`sha256sum -c --ignore-missing SHA256SUMS\` where \`shasum\` isn't installed.

Each release builds and runs a program with \`adamic build\` on macOS arm64 and both Linux platforms before it
publishes; the macOS x64 binary is checked by running its \`--version\` on an Intel Mac. Windows follows once Adamic
builds there.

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
