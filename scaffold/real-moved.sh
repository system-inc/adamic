#!/usr/bin/env bash
# Four real traces with the submodules laid and the runner's manifest moved out of the tree, the tests that read a
# manifest run without one, and what go opens on a cold and a warm cache. Never landed.
source go/setup/sandboxed-job.sh || exit 1
sandboxed_repositories || exit 1
mv .tracked "$TMPDIR/runner-manifest" || exit 1
root=$(pwd -P); export ADAMIC_BUILD_CACHE_DIR="$TMPDIR/products"; mkdir -p "$TMPDIR/traces"
sandboxed_repositories && echo "PASS laid again with no manifest"
echo "=== go, cold and warm"
opened() { grep -E '^[0-9]+ +openat\(' "$1" | grep -v ' = -1 ' | grep -oE "<$root/[^>]+>\$" | tr -d '<>' | sort -u; }
for p in ./go/command/steward/gate/ ./go/internal/regexp/; do
  cache="$TMPDIR/gocache-$(echo "$p" | tr / _)"; mkdir -p "$cache"
  for n in cold warm; do
    GOCACHE="$cache" strace -f -y -e trace=openat -o "$TMPDIR/$n.trace" go test -c -o "$TMPDIR/$n.test" "$p" || echo "FAIL go $n"
    opened "$TMPDIR/$n.trace" > "$TMPDIR/$n.opened"
  done
  go list -deps -test -f '{{$d := .Dir}}{{range .GoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{range .TestGoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{range .XTestGoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{range .EmbedFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}' "$p" | grep "^$root/" | sort -u > "$TMPDIR/listed"
  echo "GO $p cold $(wc -l < "$TMPDIR/cold.opened") warm $(wc -l < "$TMPDIR/warm.opened") cold only $(comm -23 "$TMPDIR/cold.opened" "$TMPDIR/warm.opened" | wc -l) warm only $(comm -13 "$TMPDIR/cold.opened" "$TMPDIR/warm.opened" | wc -l) listed $(wc -l < "$TMPDIR/listed") listed and not opened warm $(comm -23 "$TMPDIR/listed" "$TMPDIR/warm.opened" | wc -l)"
  comm -23 "$TMPDIR/cold.opened" "$TMPDIR/warm.opened" | head -5; comm -23 "$TMPDIR/listed" "$TMPDIR/warm.opened" | head -5
done
echo "=== the tests that read a manifest"
go test -count=1 ./go/tests/helpers/tracked/ ./go/tests/helpers/corpus_files/ ./go/compiler/build_cache/ ./go/setup/ 2>&1 | tail -30
echo "=== four traces"
sandboxed_products ./go/internal/regexp/ > "$TMPDIR/settle.log" 2>&1; echo "settle $?"
git ls-files -o > "$TMPDIR/untracked"; echo "untracked $(wc -l < "$TMPDIR/untracked") under .tracked $(grep -c '^\.tracked/' "$TMPDIR/untracked")"
calls='%file,getdents,getdents64,fchdir,clone,clone3,fork,vfork,chdir'
for p in go/command/adamic/tree_walk go/internal/regexp go/tests/cohere_settings go/command/adamic_gate; do
  n=$(echo "$p" | tr / _); go test -c -o /dev/null "./$p/" > /dev/null 2>&1
  strace -f -y -s 1048576 -e trace=$calls -o "$TMPDIR/traces/$n.trace" go test -count=1 "./$p/" 2>&1 | tail -2
  zstd -q --rm "$TMPDIR/traces/$n.trace"
done
go build -o "$TMPDIR/count" ./go/command/steward/receipts/cmd/count_receipts || exit 1
"$TMPDIR/count" -root "$root" -commit HEAD -cache "$ADAMIC_BUILD_CACHE_DIR" -untracked "$TMPDIR/untracked" -machine "/usr,/lib,/lib64,/bin,/etc,/opt,/proc,/sys,/dev,$(go env GOROOT),$(go env GOMODCACHE)" -gocache "$(go env GOCACHE)" -temporary "$TMPDIR,/tmp,/run/loom-scratch,${GOTMPDIR:-/tmp}" "$TMPDIR"/traces/*.zst > "$TMPDIR/out.jsonl"; echo "count exit $?"
cut -c1-2500 "$TMPDIR/out.jsonl"
