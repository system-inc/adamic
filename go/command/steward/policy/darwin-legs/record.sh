#!/bin/bash
# go/command/steward/policy/darwin-legs/record.sh: a pool Mac's darwin leg record of the checkout's HEAD, made by the
# darwin job the integrate road asks beside a change that touches darwin paths (#cbdpcte), as Machines made each one by
# hand on Sun2 before:
#
#   bash go/command/steward/policy/darwin-legs/record.sh --job <J-id> --base <sha> --records <directory>
#
# Run at the tree's root, with go, node and Xcode on the path as the darwin kind sets them. It builds steward from the
# tree, asks it for the change's darwinPaths and its darwin .a files (darwin-paths, darwin-a-paths), runs
# `go test -v ./go/internal/apple/...`, runs `adamic c` over each .a, and writes `<tip>.json` beside its whole log,
# `<tip>.log`, in the records directory, in the shape the Darwin step reads (darwin/leg_record.go): the job in place of
# a claim, the log's sha256, the four tools as the Mac says them, the counts, the exit and the aCheck. The records
# directory must lie outside the checkout, since a record inside the change's own tree would let it vouch for itself.
#
# Exits: the tests' exit when a record was written, so a red record is the change's red; 6 when darwinPaths can't be
# computed and no record is written; 64 for a usage error; 1 for any other step that fails before a record, each with
# one line on stderr saying which.
set -u

fail() {
	echo "darwin-record: $2" >&2
	exit "$1"
}

job="" base="" records=""
while [ $# -gt 0 ]; do
	case "$1" in
	--job | --base | --records)
		[ $# -ge 2 ] || fail 64 "$1 takes a value"
		case "$1" in
		--job) job=$2 ;;
		--base) base=$2 ;;
		--records) records=$2 ;;
		esac
		shift 2
		;;
	*) fail 64 "takes --job <J-id> --base <sha> --records <directory>, and was given $1" ;;
	esac
done
[ -n "$job" ] && [ -n "$base" ] && [ -n "$records" ] ||
	fail 64 "takes --job <J-id> --base <sha> --records <directory>, each with a value"

root=$(pwd -P)
tip=$(git rev-parse --verify 'HEAD^{commit}' 2>/dev/null) || fail 1 "the checkout has no HEAD commit to record"
base=$(git rev-parse --verify "$base^{commit}" 2>/dev/null) || fail 1 "the base $base isn't a commit in the checkout"
mkdir -p "$records" || fail 1 "can't make the records directory $records"
records=$(cd "$records" && pwd -P) || fail 1 "can't resolve the records directory"
case "$records/" in
"$root"/*) fail 1 "the records directory $records is inside the checkout, where the change could vouch for itself" ;;
esac
log="$records/$tip.log"
record="$records/$tip.json"
[ ! -e "$log" ] && [ ! -e "$record" ] || fail 1 "$records already holds a record or log of $tip"
work=$(mktemp -d "${TMPDIR:-/tmp}/darwin-record.XXXXXX") || fail 1 "can't make a work directory"

# The leg's whole output goes to the log, whose sha256 the record names, so each line below is what the record rests on.
WORK=$work TIP=$tip BASE=$base bash -s > "$log" 2>&1 <<'LEG'
set -u
echo "tip $TIP base $BASE, as $(id -un) on $(hostname -s)"
echo "go: $(go version)"
echo "node: $(command -v node) $(node --version)"
echo "xcode: $(xcodebuild -version 2>&1 | tr '\n' ' ')"
echo "sdk: $(xcrun --sdk macosx --show-sdk-version 2>&1) $(xcrun --sdk macosx --show-sdk-build-version 2>&1)"
go build -o "$WORK/steward" ./go/command/steward || { echo "build steward exit=1"; exit 1; }
digest=$("$WORK/steward" darwin-paths --base "$BASE" --sha "$TIP")
echo "darwin-paths exit=$?"
echo "DARWINPATHS $digest"
# Without darwinPaths no record can be matched, so the tests aren't run for nothing.
[ ${#digest} -eq 64 ] || exit 6
"$WORK/steward" darwin-a-paths --base "$BASE" --sha "$TIP" > "$WORK/a-paths.txt" ||
	{ echo "darwin-a-paths exit=1"; exit 1; }
echo "darwin-a-paths count $(grep -c . "$WORK/a-paths.txt")"
cat "$WORK/a-paths.txt"
echo "== go test"
go test -count=1 -timeout 30m -v ./go/internal/apple/... > "$WORK/v.log" 2>&1
v=$?
echo "v exit=$v"
echo "COUNTS pass $(grep -c -- '^\s*--- PASS' "$WORK/v.log") fail $(grep -c -- '^\s*--- FAIL' "$WORK/v.log")" \
	"skip $(grep -c -- '^\s*--- SKIP' "$WORK/v.log")"
cat "$WORK/v.log"
echo "== aCheck"
go build -o "$WORK/adamic" ./go/command/adamic || { echo "build adamic exit=1"; exit 1; }
ACHECK="$WORK/adamic" APATHS="$WORK/a-paths.txt" python3 -I - > "$WORK/acheck.json" <<'PY'
import json, os, subprocess
out = {}
for path in [line.strip() for line in open(os.environ["APATHS"]) if line.strip()]:
    run = subprocess.run([os.environ["ACHECK"], "c", path], capture_output=True, text=True)
    out[path] = {"exit": run.returncode, "errors": run.stderr[:16384]}
print(json.dumps(out, indent=2, sort_keys=True))
PY
echo "acheck exit=$?"
cat "$WORK/acheck.json"
exit "$v"
LEG
code=$?
grep -E '^(DARWINPATHS|COUNTS|v exit|darwin-|build |acheck exit|go:|node:|xcode:|sdk:)' "$log"
grep -qE '^DARWINPATHS [0-9a-f]{64}$' "$log" || fail 6 "darwinPaths wasn't computed, so no record is written; $log says why"
grep -q '^acheck exit=0$' "$log" || fail 1 "the aCheck didn't run whole, so no record is written; $log says why"

LOG=$log LOGSHA=$(shasum -a 256 < "$log" | cut -d' ' -f1) WORK=$work CODE=$code TIP=$tip JOB=$job \
	python3 -I - > "$record.writing" <<'PY'
import json, os, re, socket
text = open(os.environ["LOG"]).read()
counts = re.search(r"^COUNTS pass (\d+) fail (\d+) skip (\d+)$", text, re.M)
record = {
    "tip": os.environ["TIP"],
    "host": socket.gethostname().split(".")[0],
    "job": os.environ["JOB"],
    "log": {"sha256": os.environ["LOGSHA"], "kept": os.environ["LOG"]},
    "command": "go test -count=1 -timeout 30m -v ./go/internal/apple/...",
    # What the Mac said in the log, in tools.json's spellings, never typed here.
    "tools": {
        "xcode": "Xcode {} ({})".format(*re.search(r"^xcode: Xcode (\S+) Build version (\S+)", text, re.M).groups()),
        "sdk": "macOS {} ({})".format(*re.search(r"^sdk: (\S+) (\S+)$", text, re.M).groups()),
        "go": re.search(r"^go: go version (\S+ \S+)$", text, re.M).group(1),
        "node": re.search(r"^node: \S+ (v\S+)$", text, re.M).group(1),
    },
    "counts": {"passed": int(counts.group(1)), "failed": int(counts.group(2)), "skipped": int(counts.group(3))},
    "exit": int(os.environ["CODE"]),
    "darwinPaths": re.search(r"^DARWINPATHS ([0-9a-f]{64})$", text, re.M).group(1),
    "aCheck": json.load(open(os.path.join(os.environ["WORK"], "acheck.json"))),
}
print(json.dumps(record, indent=2, sort_keys=True))
PY
[ $? -eq 0 ] || fail 1 "the record couldn't be read from $log"
mv "$record.writing" "$record" || fail 1 "can't move the record into place"
echo "record $record, exit $code"
exit "$code"
