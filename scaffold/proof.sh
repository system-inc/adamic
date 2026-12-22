#!/usr/bin/env bash
# Whether go/progress/lane's tests write a tracked file (#tx96pq1): stamps the time, runs the package's tests over the
# tree, and names every tracked file whose change time is later. The kernel moves a file's change time on any write,
# chmod or rename and no call sets it back, so putting the old bytes back can't hide a write. The control writes one
# tracked file and puts its bytes and its modification time back, and must be named. A scaffold, never landed.
set -u
failed=0
# shellcheck disable=SC1091
source go/setup/sandboxed-job.sh || { echo "FAIL sourcing sandboxed-job.sh"; exit 1; }
sandboxed_typescript_source || { echo "FAIL sandboxed_typescript_source"; exit 1; }
sandboxed_npm adamic/language/api adamic/language/typescript || { echo "FAIL sandboxed_npm"; exit 1; }
changed() {
  git ls-files -z | python3 -I -c 'import os, sys
since = int(sys.argv[1])
for name in sys.stdin.buffer.read().split(b"\0"):
    if name and os.lstat(name).st_ctime_ns > since: print(os.fsdecode(name))' "$1"
}
stamp() { sleep 1; touch "$TMPDIR/stamp"; python3 -I -c 'import os, sys; print(os.stat(sys.argv[1]).st_ctime_ns)' "$TMPDIR/stamp"; sleep 1; }
echo "tracked files: $(git ls-files | wc -l)"
since="$(stamp)"
go test -count=1 -v ./go/progress/lane/ > "$TMPDIR/lane.log" 2>&1; code=$?
echo "lane exit $code: $(grep -c '^--- PASS' "$TMPDIR/lane.log") passed, $(grep -c '^--- FAIL' "$TMPDIR/lane.log") failed, $(grep -c '^--- SKIP' "$TMPDIR/lane.log") skipped"
grep -E '^--- (PASS|FAIL|SKIP): Test(LaneGenerateApi|Apply)' "$TMPDIR/lane.log"
grep -E '^--- (FAIL|SKIP)' "$TMPDIR/lane.log"; [ "$code" = 0 ] || { tail -60 "$TMPDIR/lane.log" | cut -c1-300; failed=1; }
changed "$since" > "$TMPDIR/written.txt"
echo "TRACKED FILES CHANGED DURING THE RUN: $(wc -l < "$TMPDIR/written.txt")"; head -60 "$TMPDIR/written.txt"
since="$(stamp)"
python3 -I - adamic/language/adapt/40-explicit-any/class-rules.json <<'PY'
import os, sys
held, before = open(sys.argv[1], "rb").read(), os.stat(sys.argv[1])
open(sys.argv[1], "wb").write(b"half")
open(sys.argv[1], "wb").write(held)
os.utime(sys.argv[1], ns=(before.st_atime_ns, before.st_mtime_ns))
PY
git diff --quiet || { echo "FAIL the control left the tree changed"; failed=1; }
control="$(changed "$since")"; echo "control names: $control"
[ "$control" = adamic/language/adapt/40-explicit-any/class-rules.json ] || { echo "FAIL the control"; failed=1; }
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
