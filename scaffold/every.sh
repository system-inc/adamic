#!/usr/bin/env bash
# The counter that lists every refused path, held to its own counts, and what go opens on a cold and a warm cache, a
# file per process so no call is cut in two. Never landed.
source go/setup/sandboxed-job.sh || exit 1
sandboxed_repositories > /dev/null || exit 1
mv .tracked "$TMPDIR/runner-manifest" || exit 1
root=$(pwd -P); mkdir -p "$TMPDIR/products" "$TMPDIR/traces"; export ADAMIC_BUILD_CACHE_DIR="$TMPDIR/products"
opened() { cat "$1".* | grep -E '^openat\(' | grep -v ' = -1 ' | grep -oE "= [0-9]+<$root/[^>]+>" | sed 's/^= [0-9]*<//; s/>$//' | sort -u; }
for p in ./go/command/steward/gate/ ./go/internal/regexp/ ./go/compiler/lower/; do
  name=$(echo "$p" | tr / _); cache="$TMPDIR/gocache-$name"; mkdir -p "$cache"
  for n in cold warm; do
    mkdir -p "$TMPDIR/$n$name"
    GOCACHE="$cache" strace -f -ff -y -e trace=openat,execve -o "$TMPDIR/$n$name/t" go test -c -o "$TMPDIR/$n.test" "$p" || echo "FAIL go $n"
    opened "$TMPDIR/$n$name/t" > "$TMPDIR/$n.opened"
    echo "GO $p $n compiled $(cat "$TMPDIR/$n$name"/t.* | grep -cE '^execve\("[^"]*/compile"')"
  done
  go list -deps -test -f '{{$d := .Dir}}{{range .GoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{range .CgoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{range .HFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{range .CFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{range .SFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{range .EmbedFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}' "$p" | grep "^$root/" | grep -v '//' | sort -u > "$TMPDIR/listed"
  echo "GO $p listed $(wc -l < "$TMPDIR/listed") not opened cold $(comm -23 "$TMPDIR/listed" "$TMPDIR/cold.opened" | wc -l) warm $(comm -23 "$TMPDIR/listed" "$TMPDIR/warm.opened" | wc -l); opened cold only $(comm -23 "$TMPDIR/cold.opened" "$TMPDIR/warm.opened" | wc -l)"
  comm -23 "$TMPDIR/listed" "$TMPDIR/warm.opened" | head -4; echo "cold only"; comm -23 "$TMPDIR/cold.opened" "$TMPDIR/warm.opened" | sed "s#^$root/##" | awk -F/ '{print NF>1 && $NF ~ /\./ ? "file "$0 : "folder "$0}' | sort | uniq -c | sort -rn | awk '{print $2}' | sort | uniq -c
  comm -23 "$TMPDIR/cold.opened" "$TMPDIR/warm.opened" | grep -E '\.[a-z]+$' | head -6
done
go vet ./go/command/steward/receipts/... && go test -count=1 ./go/command/steward/receipts/... 2>&1 | tail -3
git ls-files -o > "$TMPDIR/untracked"; calls='%file,getdents,getdents64,fchdir,clone,clone3,fork,vfork,chdir'
for p in go/command/steward/gate go/tests/cohere_settings go/command/adamic_gate; do
  n=$(echo "$p" | tr / _); go test -c -o /dev/null "./$p/" > /dev/null 2>&1
  strace -f -y -s 1048576 -e trace=$calls -o "$TMPDIR/traces/$n.trace" go test -count=1 "./$p/" 2>&1 | tail -1
  zstd -q --rm "$TMPDIR/traces/$n.trace"
done
go build -o "$TMPDIR/count" ./go/command/steward/receipts/cmd/count_receipts || exit 1
judge() { "$TMPDIR/count" -root "$root" -commit HEAD -cache "$ADAMIC_BUILD_CACHE_DIR" -untracked "$TMPDIR/untracked" -machine "/usr,/lib,/lib64,/bin,/etc,/opt,/proc,/sys,/dev,$(go env GOROOT),$(go env GOMODCACHE)" -gocache "$(go env GOCACHE)" -temporary "$TMPDIR,/tmp,/run/loom-scratch" "$@" "$TMPDIR"/traces/*.zst; }
judge > "$TMPDIR/plain" || exit 1; judge -every "$TMPDIR/every.tsv" > "$TMPDIR/listed.jsonl" || exit 1
cmp "$TMPDIR/plain" "$TMPDIR/listed.jsonl" && echo "PASS the lines are the same with the list on"
awk -F'\t' '{print $1, $2}' "$TMPDIR/every.tsv" | sort | uniq -c | awk '{print $2, $3, $1}' | sort > "$TMPDIR/a"
python3 -I -c 'import sys,json
for l in open(sys.argv[1]):
  r=json.loads(l)
  for x in r["refusals"]: print(r["folder"],x["rule"],x["paths"])' "$TMPDIR/plain" | sort > "$TMPDIR/b"
cmp "$TMPDIR/a" "$TMPDIR/b" && echo "PASS every path counted is listed: $(wc -l < "$TMPDIR/every.tsv")"
grep -v GoCache "$TMPDIR/every.tsv" | head -60 | cut -c1-260
