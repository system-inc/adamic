#!/usr/bin/env bash
# Round 4 of task #0g4eykb, a scaffold never landed: `bash scaffold/proof4.sh trace <package dir>` settles the package's
# products untraced, then runs its tests with -timeout 0 under strace and names the program behind every path of the
# tree it opens or stats. Run from the tree's root after sandboxed_repositories.
set -u
mode="$1"; shift
root=$PWD
if [ "$mode" = trace ]; then
  package="$1"
  started=$SECONDS
  bash -c "source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_products ./$package" \
    > "$TMPDIR/settle.log" 2>&1
  echo "settle exit=$? in $((SECONDS - started)) s"; tail -2 "$TMPDIR/settle.log"
  started=$SECONDS
  strace -f --seccomp-bpf -qq -y -s 400 \
    -e trace=open,openat,openat2,stat,newfstatat,statx,execve,clone,clone3,fork,vfork \
    -o "$TMPDIR/run.strace" go test -count=1 -timeout 0 "./$package/" > "$TMPDIR/run.log" 2>&1
  echo "run exit=$? in $((SECONDS - started)) s, $(du -h "$TMPDIR/run.strace" | cut -f1) of trace"
  tail -4 "$TMPDIR/run.log"
  LC_ALL=C grep -F -e "$root" -e execve -e clone -e fork "$TMPDIR/run.strace" |
    python3 -I "$root/scaffold/trace_attribute.py" "$root" "$TMPDIR/run.tsv"
  # Every program that opened an oracle fixture, and how many, then every program by how many tree paths it touched.
  python3 -I - "$TMPDIR/run.tsv" <<'PY'
import collections, sys
oracle, everything, samples = collections.Counter(), collections.Counter(), collections.defaultdict(list)
for line in open(sys.argv[1]):
    path, programs = line.rstrip("\n").split("\t")
    for each in programs.split(" | "):
        everything[each] += 1
        if path.startswith("go/tests/oracle/testdata/"):
            oracle[each] += 1
            if len(samples[each]) < 3:
                samples[each].append(path)
print("ORACLE-READERS", sum(1 for line in open(sys.argv[1]) if line.startswith("go/tests/oracle/testdata/")))
for each, count in oracle.most_common(40):
    print(f"ORACLE {count} {each} e.g. {samples[each]}")
for each, count in everything.most_common(60):
    print(f"PROGRAM {count} {each}")
PY
  awk -F'\t' '{print "PATH", $1, "\t", $2}' "$TMPDIR/run.tsv"
fi
