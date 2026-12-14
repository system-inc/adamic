#!/bin/sh
# build.sh <version> <commit> <outdir> builds one Adamic release's binaries: adamic-darwin-amd64, adamic-darwin-arm64,
# adamic-linux-amd64 and adamic-linux-arm64, and their SHA256SUMS, from the tree it sits in. Windows isn't among them
# until go/command/adamic builds for it (#0pynmhm).
#
# It is the one recipe for a release. GitHub's release workflow and Loom's reproducibility job both run it and spell no
# flags of their own, so the two builds can't drift, and the workflow drafts a release only when its SHA256SUMS equals
# the one Loom's job printed byte for byte (#ghrelease). So everything that reaches the bytes is fixed here:
# - go is exactly go.mod's toolchain line, with GOTOOLCHAIN=local, so a newer go on the machine is refused, never used;
# - GOFLAGS, GOAMD64, GOARM64 and GOEXPERIMENT are unset and GOENV=off, so a box's -mod=vendor, a tuned instruction
#   level, an experiment, or a `go env -w` file in the user's config never reaches the build;
# - -trimpath, so no path of the machine is in the binary, and -buildvcs=false, so buildinfo never carries vcs.time
#   and vcs.modified, which differ between a GitHub checkout and a sealed Loom tree. go stamps no vcs settings in
#   workspace mode today, and adamic builds through go.work, so the flag changes no byte now (J-ze206nk built both
#   trees without it and their sums agreed); it holds the bytes still if the build ever leaves workspace mode;
# - the version and commit are stamped by -X (go/command/adamic/main.go:releaseVersion,releaseCommit), and read back from the
#   host's own binary, since go build accepts an -X naming a variable that is gone and stamps nothing.
#
# It prints go version, then PASS or FAIL a step, then SHA256SUMS whole, so a Loom job's ending carries the sums in its
# tail. It exits 1 on the first failure, 2 on a usage error.
set -eu
unset CDPATH

if [ $# -ne 3 ]; then
	echo "usage: go/release/build.sh <version> <commit> <outdir>" >&2
	exit 2
fi
version=$1 commit=$2 outdir=$3

fail() {
	echo "FAIL $*"
	exit 1
}

case $version in
'' | *[!0-9.]* | .* | *. | *..*) fail "version $version isn't <digits>.<digits>.<digits>" ;;
*.*.*.*) fail "version $version isn't <digits>.<digits>.<digits>" ;;
*.*.*) ;;
*) fail "version $version isn't <digits>.<digits>.<digits>" ;;
esac
case $commit in
*[!0-9a-f]*) fail "commit $commit isn't 40 lowercase hex" ;;
esac
[ ${#commit} -eq 40 ] || fail "commit $commit isn't 40 lowercase hex"

# The tree's root, so the recipe builds the same package from wherever it is run.
tree=$(cd "$(dirname "$0")/../.." && pwd)
cd "$tree"
[ -f go.mod ] && [ -d go/command/adamic ] || fail "$tree isn't adamic's tree"

unset GOFLAGS GOAMD64 GOARM64 GOEXPERIMENT
export GOENV=off GOTOOLCHAIN=local CGO_ENABLED=0
pinned=$(awk '$1 == "toolchain" { print $2; exit }' go.mod)
[ -n "$pinned" ] || fail "go.mod names no toolchain"
go version
running=$(go env GOVERSION)
[ "$running" = "$pinned" ] || fail "go is $running, and go.mod's toolchain is $pinned"
echo "PASS go is $pinned"

mkdir -p "$outdir"
outdir=$(cd "$outdir" && pwd)
for target in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64; do
	os=${target%/*} arch=${target#*/}
	asset=adamic-$os-$arch
	GOOS=$os GOARCH=$arch go build -trimpath -buildvcs=false \
		-ldflags "-X main.releaseVersion=$version -X main.releaseCommit=$commit" \
		-o "$outdir/$asset" ./go/command/adamic || fail "build $asset"
	echo "PASS build $asset"
done

# The host's own binary, when the host is one of the four, says the version and commit it was stamped with.
host=adamic-$(go env GOHOSTOS)-$(go env GOHOSTARCH)
if [ -f "$outdir/$host" ]; then
	first=$("$outdir/$host" --version | head -n 1)
	[ "$first" = "adamic $version ($commit)" ] || fail "$host --version says '$first', want 'adamic $version ($commit)'"
	echo "PASS $host says adamic $version ($commit)"
else
	echo "PASS no host binary to read back: this host is $host"
fi

if command -v sha256sum > /dev/null 2>&1; then
	digest() { sha256sum "$@"; }
else
	digest() { shasum -a 256 "$@"; }
fi
(cd "$outdir" && digest adamic-darwin-amd64 adamic-darwin-arm64 adamic-linux-amd64 adamic-linux-arm64) |
	LC_ALL=C sort -k 2 > "$outdir/SHA256SUMS"
[ "$(wc -l < "$outdir/SHA256SUMS")" -eq 4 ] || fail "SHA256SUMS holds no line for each of the four"
echo "PASS SHA256SUMS"
cat "$outdir/SHA256SUMS"
