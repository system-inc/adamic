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
if [ "$mode" = attribute ]; then
  # attribute <package dir>: settles untraced, builds the package's test binary, then runs its tests one at a time
  # through test2json while open_watch.py logs each open in the tree with its time, and names the test running at
  # each open of an oracle fixture: inotify slows nothing, and one test at a time makes the time name the test.
  package="$1"
  started=$SECONDS
  bash -c "source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_products ./$package" \
    > "$TMPDIR/settle.log" 2>&1
  echo "settle exit=$? in $((SECONDS - started)) s"; tail -2 "$TMPDIR/settle.log"
  go test -c -o "$TMPDIR/package.test" "./$package/" || { echo "FAIL build"; exit 1; }
  python3 -I "$root/scaffold/open_watch.py" "$root" "$TMPDIR/opens.txt" "$TMPDIR/run.stop" 2> "$TMPDIR/watch.log" &
  watcherPid=$!
  sleep 5
  started=$SECONDS
  (cd "$package" && go tool test2json -t "$TMPDIR/package.test" -test.v=test2json -test.parallel=1 -test.timeout=0 \
    -test.skip '^TestProduct_' > "$TMPDIR/events.json" 2> "$TMPDIR/run.err")
  echo "run exit=$? in $((SECONDS - started)) s"
  touch "$TMPDIR/run.stop"
  wait "$watcherPid"
  cat "$TMPDIR/watch.log"
  python3 -I - "$TMPDIR/events.json" "$TMPDIR/opens.txt" <<'PY'
import collections, datetime, json, sys
def seconds(stamp):
    return datetime.datetime.fromisoformat(stamp.replace("Z", "+00:00")).timestamp()
running, spans = {}, []
outcomes = collections.Counter()
for line in open(sys.argv[1]):
    try:
        event = json.loads(line)
    except ValueError:
        continue
    test = event.get("Test")
    if not test or "Time" not in event:
        continue
    if event["Action"] == "run":
        running[test] = seconds(event["Time"])
    elif event["Action"] in ("pass", "fail", "skip") and test in running:
        spans.append((running.pop(test), seconds(event["Time"]), test))
        outcomes[event["Action"]] += 1
print("TESTS", dict(outcomes))
def holder(when):
    best = None
    for start, end, test in spans:
        if start <= when <= end and (best is None or end - start < best[1] - best[0]):
            best = (start, end, test)
    return best[2] if best else "(between tests)"
oracle, other = collections.Counter(), collections.Counter()
samples, distinct = collections.defaultdict(list), collections.defaultdict(set)
for line in open(sys.argv[2]):
    when, path = line.split(" ", 1)
    path = path.strip()
    test = holder(float(when))
    if path.startswith("go/tests/oracle/testdata/"):
        oracle[test] += 1
        distinct[test].add(path)
        if len(samples[test]) < 4:
            samples[test].append(path)
    else:
        other[(test, path.split("/")[0] + "/" + "/".join(path.split("/")[1:3]))] += 1
print("ORACLE-OPENS", sum(oracle.values()), "distinct", len(set().union(*distinct.values())) if distinct else 0)
for test, count in oracle.most_common(40):
    print(f"ORACLE {count} opens, {len(distinct[test])} files: {test} e.g. {samples[test]}")
for (test, place), count in other.most_common(30):
    print(f"OTHER {count} {test} {place}")
first = {}
for line in open(sys.argv[2]):
    when, path = line.split(" ", 1)
    path = path.strip()
    if path not in first:
        first[path] = holder(float(when))
for path in sorted(first):
    print(f"OPENED {path}\t{first[path]}")
failed = [json.loads(line).get("Test") for line in open(sys.argv[1]) if '"Action":"fail"' in line]
print("FAILED", [name for name in failed if name][:40])
PY
  # The same run under strace, opens and stats with the program behind each, every test at once as the gate runs them.
  started=$SECONDS
  (cd "$package" && strace -f --seccomp-bpf -qq -y -s 400 \
    -e trace=open,openat,openat2,stat,lstat,newfstatat,statx,execve,clone,clone3,fork,vfork \
    -o "$TMPDIR/run.strace" "$TMPDIR/package.test" -test.timeout=0 -test.skip '^TestProduct_' > "$TMPDIR/straced.log" 2>&1)
  echo "straced run exit=$? in $((SECONDS - started)) s, $(du -h "$TMPDIR/run.strace" | cut -f1) of trace"
  LC_ALL=C grep -F -e "$root" -e execve -e clone -e fork "$TMPDIR/run.strace" |
    python3 -I "$root/scaffold/trace_attribute.py" "$root" "$TMPDIR/run.tsv"
  rm -f "$TMPDIR/run.strace"
  python3 -I - "$TMPDIR/run.tsv" <<'PY'
import collections, sys
oracle, samples = collections.Counter(), collections.defaultdict(list)
for line in open(sys.argv[1]):
    path, programs = line.rstrip("\n").split("\t")
    if path.startswith("go/tests/oracle/testdata/"):
        for each in programs.split(" | "):
            oracle[each] += 1
            if len(samples[each]) < 3:
                samples[each].append(path)
print("STRACED-ORACLE", sum(1 for line in open(sys.argv[1]) if line.startswith("go/tests/oracle/testdata/")))
for each, count in oracle.most_common(30):
    print(f"STRACED {count} {each} e.g. {samples[each]}")
PY
  awk -F'\t' '{print "STRACED-PATH", $1, "\t", $2}' "$TMPDIR/run.tsv"
fi
if [ "$mode" = execs ]; then
  # execs <package dir>: settles untraced, then runs the package's tests as the gate does with inotify logging every
  # open of a tree file (which slows nothing) and strace stopping on execve alone (cheap), so every program the run
  # starts is named with its arguments; then counts what one `git diff-files` stats in the tree.
  package="$1"
  started=$SECONDS
  bash -c "source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_products ./$package" \
    > "$TMPDIR/settle.log" 2>&1
  echo "settle exit=$? in $((SECONDS - started)) s"; tail -2 "$TMPDIR/settle.log"
  go test -count=1 -run '^$' "./$package/" > /dev/null 2>&1
  python3 -I "$root/scaffold/open_watch.py" "$root" "$TMPDIR/opens.txt" "$TMPDIR/run.stop" 2> "$TMPDIR/watch.log" &
  watcherPid=$!
  sleep 5
  started=$SECONDS
  if [ "${EXECS_TRACED:-yes}" = yes ]; then
    strace -f --seccomp-bpf -qq -s 300 -e trace=execve -o "$TMPDIR/execs.strace" \
      go test -count=1 -timeout 0 "./$package/" > "$TMPDIR/run.log" 2>&1
  else
    # worker's run doesn't end under strace, even stopping on execve alone (J-0nmkha4), so this run is watched by
    # inotify only, and the git sweep is shown on its own below.
    : > "$TMPDIR/execs.strace"
    go test -count=1 -timeout 0 "./$package/" > "$TMPDIR/run.log" 2>&1
  fi
  echo "run exit=$? in $((SECONDS - started)) s"; tail -3 "$TMPDIR/run.log"
  touch "$TMPDIR/run.stop"
  wait "$watcherPid"
  cat "$TMPDIR/watch.log"
  python3 -I - "$TMPDIR/execs.strace" "$TMPDIR/opens.txt" <<'PY'
import collections, re, sys
programs = collections.Counter()
for line in open(sys.argv[1]):
    if "execve(" not in line or "= -1" in line:
        continue
    words = re.findall(r'"((?:[^"\\]|\\.)*)"', line.split("execve(", 1)[1])
    if not words:
        continue
    name = words[0].rsplit("/", 1)[-1]
    argv = words[1:]
    if name == "git":
        rest = [word for word in argv[1:] if not word.startswith("-c")]
        place = ""
        if "-C" in argv:
            place = argv[argv.index("-C") + 1]
        sub = next((word for word in argv[1:] if not word.startswith("-") and word != place), "?")
        programs[f"git {sub} in {place.split('/loom-job')[-1] or '.'}"] += 1
    elif name == "go":
        programs["go " + " ".join(argv[1:3])] += 1
    else:
        programs[name] += 1
for each, count in programs.most_common(60):
    print(f"EXEC {count} {each}")
opened = set()
for line in open(sys.argv[2]):
    opened.add(line.split(" ", 1)[1].strip())
oracle = sorted(path for path in opened if path.startswith("go/tests/oracle/testdata/"))
print("OPENED", len(opened), "tree files;", len(oracle), "under go/tests/oracle/testdata:", oracle[:40])
for path in sorted(opened):
    print("OPEN", path)
PY
  strace -f -qq -e trace=stat,lstat,newfstatat,statx -o "$TMPDIR/diff-files.strace" \
    git -C "$root" diff-files --ignore-submodules --name-only -z > /dev/null
  echo "DIFF-FILES stats: $(grep -c . "$TMPDIR/diff-files.strace") calls," \
    "$(grep -c '/go/tests/oracle/testdata/\|"go/tests/oracle/testdata/' "$TMPDIR/diff-files.strace") under go/tests/oracle/testdata," \
    "$(git ls-files go/tests/oracle/testdata | wc -l) tracked there"
  grep -m3 'go/tests/oracle/testdata/' "$TMPDIR/diff-files.strace"
  strace -f -qq -e trace=stat,lstat,newfstatat,statx -o "$TMPDIR/ls-files.strace" \
    git -C "$root" ls-files -s -v -z > /dev/null
  echo "LS-FILES stats: $(grep -c . "$TMPDIR/ls-files.strace") calls," \
    "$(grep -c 'go/tests/oracle/testdata/' "$TMPDIR/ls-files.strace") under go/tests/oracle/testdata"
fi
