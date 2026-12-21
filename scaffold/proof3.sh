#!/usr/bin/env bash
# Round 3 of task #0g4eykb, a scaffold never landed, run from the tree's root after sandboxed_repositories:
#   bash scaffold/proof3.sh probe <package dir>...   the read sets the unit_key probe prints, paths alone
#   bash scaffold/proof3.sh trace <package dir>      the head's probe, then the settle and the run under strace
#   bash scaffold/proof3.sh measure                  main's and the head's keys over the last 20 merges
set -u
mode="$1"
shift
root=$PWD
module=github.com/system-inc/adamic
git_commit() { git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null "$@"; }

# probe <package dir>...: each package's closure files, read files and named paths as the probe prints them, without
# the hashes, the way withoutModuleFiles false keys them.
probe() {
  local packages=""
  for each in "$@"; do packages="$packages $module/$each"; done
  PROBE_PACKAGES="$packages" PROBE_ROOT=$root go test -count=1 -run '^TestScaffoldProbeReadSet$' -v \
    ./go/command/steward/unit_key/ > "$TMPDIR/probe.log" 2>&1 || { echo "FAIL probe"; tail -20 "$TMPDIR/probe.log"; return 1; }
  grep -E '^PROBE \S+ (closure|reads-false|readname-false) ' "$TMPDIR/probe.log" | awk '{print $1, $2, $3, $4}'
}

if [ "$mode" = probe ]; then
  probe "$@"
elif [ "$mode" = trace ]; then
  # trace <package dir>...: the head's read sets of every package, then one settle of all their products and each
  # package's own run, each under strace written raw to disk (a pipe held the traced builds back to its reader's
  # pace), then filtered: grep keeps the lines the filter can use, trace_filter.py maps each path to the tree.
  command -v strace > /dev/null || { echo "STOP strace is not on this box"; exit 3; }
  strace -V | head -1
  probe "$@" || exit 1
  calls=open,openat,openat2,stat,newfstatat,statx,execve,clone,clone3,fork,vfork
  traced() {
    local part="$1" started=$SECONDS; shift
    local file="$TMPDIR/${part//\//_}"
    # --seccomp-bpf stops a process only at the calls traced, so Go's other syscalls run at full speed.
    strace -f --seccomp-bpf -qq -y -e trace=$calls -o "$file.strace" "$@" > "$file.log" 2>&1
    echo "$part exit=$? in $((SECONDS - started)) s, $(du -h "$file.strace" | cut -f1) of trace"
    tail -5 "$file.log"
    LC_ALL=C grep -F -e "$root" -e execve -e clone -e fork "$file.strace" |
      python3 -I "$root/scaffold/trace_filter.py" "$root" "$file.tsv"
    rm -f "$file.strace"
    awk -F'\t' -v part="$part" '{print "TRACED", part, $1, $2}' "$file.tsv"
    echo "$part filtered in $((SECONDS - started)) s all told"
  }
  # The settle runs 682 product tests over 12 packages, about 990 s untraced (J-957vzz7); under strace it outran two
  # hours, so its opens are read with inotify (open_watch.py), which slows nothing, and without the program behind each.
  settled=""
  for each in "$@"; do settled="$settled ./$each"; done
  python3 -I "$root/scaffold/open_watch.py" "$root" "$TMPDIR/settle-opened.txt" "$TMPDIR/settle.stop" \
    2> "$TMPDIR/open_watch.log" &
  watcherPid=$!
  sleep 5
  started=$SECONDS
  bash -c "source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_products$settled" \
    > "$TMPDIR/settle.log" 2>&1
  echo "settle exit=$? in $((SECONDS - started)) s"
  tail -3 "$TMPDIR/settle.log"
  touch "$TMPDIR/settle.stop"
  wait "$watcherPid"
  cat "$TMPDIR/open_watch.log"
  awk '{print "TRACED", "settle", $1, "inotify"}' "$TMPDIR/settle-opened.txt"
  for each in "$@"; do
    traced "test:$each" go test -count=1 "./$each/"
  done
elif [ "$mode" = measure ]; then
  # The job's tree is main's, 88c816e1, with scaffold/ on top. The head's binaries build in a worktree of it with the
  # head's changed files laid over (scaffold/head/<path>.txt); each historical tree is rebuilt in a worktree from
  # main's by the reverse of each merge's diff (scaffold/merges/<n>-<merge>.patch, newest first), one local commit a
  # tree, so unit_keys reads a tree that is its commit. Every tree holds the same cohere pin, copied in once.
  scaffoldFiles=$(git ls-files scaffold)
  worktree() {
    git worktree add -q --detach "$1" HEAD || return 1
    (cd "$1" && git rm -q $scaffoldFiles && git_commit commit -q -m "without the scaffold") || return 1
    rmdir "$1/libraries/cohere" 2>/dev/null
    cp -a libraries/cohere "$1/libraries/cohere"
  }
  worktree "$TMPDIR/head" || { echo "FAIL head worktree"; exit 1; }
  for overlay in $(cd scaffold/head && find . -name '*.txt' | sed 's#^\./##; s#\.txt$##'); do
    mkdir -p "$(dirname "$TMPDIR/head/$overlay")" && cp "scaffold/head/$overlay.txt" "$TMPDIR/head/$overlay"
  done
  (cd "$TMPDIR/head" && go build -o "$TMPDIR/unit_keys_head" ./go/command/steward/unit_key/cmd/unit_keys &&
    go build -o "$TMPDIR/reads_lines_head" ./go/internal/reads_lines/cmd/reads_lines) || { echo "FAIL head build"; exit 1; }
  go build -o "$TMPDIR/unit_keys_main" ./go/command/steward/unit_key/cmd/unit_keys || { echo "FAIL main build"; exit 1; }
  history="$TMPDIR/history"
  worktree "$history" || { echo "FAIL history worktree"; exit 1; }
  echo "history clean: $(git -C "$history" status --porcelain | wc -l) lines of status"
  mkdir -p "$TMPDIR/keys" "$TMPDIR/executors"
  # keys <name>: both rules' keys of the history worktree's commit, as <name>, and the head's executors.txt for it.
  keys() {
    local name="$1" kept started=$SECONDS
    kept=$(git -C "$history" rev-parse HEAD)
    (cd "$history" && "$TMPDIR/unit_keys_main" -floor none > "$TMPDIR/keys/main-$name.jsonl" 2> "$TMPDIR/keys/main-$name.err") ||
      echo "SKIP $name main's unit_keys: $(tail -2 "$TMPDIR/keys/main-$name.err")"
    (cd "$history" && "$TMPDIR/reads_lines_head" -write) || { echo "SKIP $name generator"; return; }
    echo "REGEN $name $(git -C "$history" diff --numstat -- go/command/steward/policy/executors.txt)" \
      "reads lines changed: $(git -C "$history" diff -U0 -- go/command/steward/policy/executors.txt | grep -c '^[-+]reads ')"
    cp "$history/go/command/steward/policy/executors.txt" "$TMPDIR/executors/$name.txt"
    (cd "$history" && git_commit commit -q -am "guard-only lines by the head's generator")
    (cd "$history" && "$TMPDIR/unit_keys_head" -floor none > "$TMPDIR/keys/head-$name.jsonl" 2> "$TMPDIR/keys/head-$name.err") ||
      echo "SKIP $name head's unit_keys: $(tail -2 "$TMPDIR/keys/head-$name.err")"
    git -C "$history" checkout -q --detach "$kept"
    echo "KEYED $name in $((SECONDS - started)) s"
  }
  ls scaffold/merges | sort -n > "$TMPDIR/patches.txt"
  while read -r patch; do
    merge=${patch#*-}; merge=${merge%.patch}
    keys "$merge"
    git -C "$history" apply --binary -R "$root/scaffold/merges/$patch" || { echo "FAIL reverse of $patch"; break; }
    git -C "$history" add -A . && (cd "$history" && git_commit commit -q -m "parent of $merge")
    echo "$merge" >> "$TMPDIR/merges.txt"
    git -C "$history" diff --name-only HEAD~1 HEAD > "$TMPDIR/keys/changed-$merge.txt"
  done < "$TMPDIR/patches.txt"
  keys parent-of-last
  python3 -I - "$TMPDIR" <<'PY'
import fnmatch, json, os, sys
scratch = sys.argv[1]
merges = [line.strip() for line in open(f"{scratch}/merges.txt")]
names = merges + ["parent-of-last"]
def keys(name):
    path = f"{scratch}/keys/{name}.jsonl"
    if not os.path.exists(path) or os.path.getsize(path) == 0:
        return None
    return {r["package"]: r.get("key") or "refused" for r in map(json.loads, open(path)) if "package" in r}
inventoried = {"go/command/adamic", "go/compiler/ir", "go/compiler/javascript", "go/compiler/load", "go/compiler/lower",
               "go/compiler/native", "go/compiler/native_runtime", "go/internal/flow"}
total_main = total_head = merges_read = 0
for index, merge in enumerate(merges):
    parent = names[index + 1]
    main_p, main_m, head_p, head_m = keys(f"main-{parent}"), keys(f"main-{merge}"), keys(f"head-{parent}"), keys(f"head-{merge}")
    if None in (main_p, main_m, head_p, head_m):
        print(f"MERGE {merge[:12]} skipped: a tree's keys are missing")
        continue
    merges_read += 1
    moved_main = {u for u in main_m if main_m[u] != main_p.get(u)}
    moved_head = {u for u in head_m if head_m[u] != head_p.get(u)}
    total_main += len(moved_main)
    total_head += len(moved_head)
    print(f"MERGE {merge[:12]} units {len(main_m)} moved main {len(moved_main)} head {len(moved_head)}")
    changed = [line.strip() for line in open(f"{scratch}/keys/changed-{merge}.txt")]
    marks = [line.split()[1:3] for line in open(f"{scratch}/executors/{merge}.txt") if line.startswith("guard-only ")]
    for unit in sorted(moved_main - moved_head):
        named = sorted({f"{path} <- {compiler} {glob}" for path in changed for compiler, glob in marks
                        if compiler in inventoried and fnmatch.fnmatchcase(path, glob)})
        print(f"  KEPT {unit.removeprefix('github.com/system-inc/adamic/')}: {len(named)} named: " + "; ".join(named[:8]) +
              (f" (+{len(named) - 8} more)" if len(named) > 8 else ""))
    for unit in sorted(moved_head - moved_main):
        print(f"  NEWLY MOVED {unit}")
share = f"{(total_main - total_head) / total_main:.1%}" if total_main else "none"
print(f"TOTAL over {merges_read} merges: moved under main {total_main}, under the head {total_head}, "
      f"kept {total_main - total_head} ({share} of main's)")
PY
fi
