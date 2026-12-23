#!/usr/bin/env bash
# A sealed recording: some of the suite's packages under strace inside a Loom job, as the job's own user with its own
# home and PATH, counted by step 0 with every refused path listed. Never landed.
source go/setup/sandboxed-job.sh || exit 1
sandboxed_repositories && sandboxed_typescript_source && sandboxed_npm adamic/language/api adamic/language/typescript || exit 1
if [ -d .tracked ]; then mv .tracked "$TMPDIR/runner-manifest" || exit 1; fi
export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1 GOFLAGS="-buildvcs=false -trimpath"
root=$(pwd -P); export ADAMIC_BUILD_CACHE_DIR="$TMPDIR/products"; mkdir -p "$TMPDIR/traces" "$TMPDIR/said"
echo "USER $(id -un) HOME $HOME PATH $PATH TMPDIR $TMPDIR GOCACHE $(go env GOCACHE) GOPATH $(go env GOPATH) ROOT $root ADAMIC_TOOLS ${ADAMIC_TOOLS:-unset}"
set -- $PACKAGES; echo "SEALED $# packages, $(nproc) cores"
sandboxed_products $(printf './%s/ ' "$@") > "$TMPDIR/settle.log" 2>&1 || { echo "the products didn't settle"; tail -20 "$TMPDIR/settle.log"; exit 1; }
echo "SETTLED at $SECONDS s"
go test -count=1 -run '^$' $(printf './%s/ ' "$@") > /dev/null 2>&1
one() {
  n=$(echo "$1" | sed 's#/#__#g'); began=$SECONDS
  mkfifo "$TMPDIR/pipe-$n"; zstd -q -o "$TMPDIR/traces/$n.trace.zst" < "$TMPDIR/pipe-$n" & packer=$!
  timeout --kill-after=20 500 strace -f --seccomp-bpf --decode-fds=path -q -e signal=none -s 8192 \
    -e trace=%file,getdents,getdents64,fchdir,clone,clone3,fork,vfork -o "$TMPDIR/pipe-$n" \
    go test -count=1 -timeout 0 "./$1/" > "$TMPDIR/said/$n" 2>&1; code=$?
  wait "$packer"; { [ "$code" != 124 ] && [ "$code" != 137 ]; } || mv "$TMPDIR/traces/$n.trace.zst" "$TMPDIR/said/$n.cut"; echo "TRACED $1 exit $code in $((SECONDS - began)) s, $(stat -c %s "$TMPDIR/traces/$n.trace.zst" 2> /dev/null || echo cut) bytes: $(grep -E '^(ok|FAIL|---? FAIL|--- FAIL)' "$TMPDIR/said/$n" | head -2 | tr '\n' ' ' | cut -c1-160)"
}
export -f one; printf '%s\n' "$@" | xargs -P 16 -I{} bash -c 'one {}'
echo "RECORDED at $SECONDS s"
for s in "$TMPDIR"/said/*; do grep -qE "^--- FAIL" "$s" 2> /dev/null && { echo "RED $(basename "$s")"; grep -vE "^(ok|=== )" "$s" | head -14 | cut -c1-300; }; done
python3 -I scaffold/git_shapes.py "$root" "$TMPDIR"/traces/*.zst; echo "SHAPED at $SECONDS s"
git ls-files -o > "$TMPDIR/untracked"
for sub in libraries/cohere libraries/cohere/libraries/typescript_go; do git -C "$sub" ls-files -o | sed "s#^#$sub/#"; done >> "$TMPDIR/untracked"
go build -o "$TMPDIR/count" ./go/command/steward/receipts/cmd/count_receipts || exit 1
"$TMPDIR/count" -every "$TMPDIR/every.tsv" -root "$root" -commit HEAD -cache "$ADAMIC_BUILD_CACHE_DIR" -untracked "$TMPDIR/untracked" \
  -machine "/usr,/lib,/lib32,/lib64,/bin,/sbin,/etc,/opt,/proc,/sys,/dev,$(go env GOROOT),$(go env GOMODCACHE)" \
  -gocache "$(go env GOCACHE)" -temporary "$TMPDIR,/tmp" "$TMPDIR"/traces/*.zst > "$TMPDIR/runs.jsonl"; code=$?
echo "COUNTED exit $code at $SECONDS s, $(wc -l < "$TMPDIR/runs.jsonl") runs, $(wc -l < "$TMPDIR/every.tsv") paths"
echo "=== RUNS BEGIN"; gzip -9c "$TMPDIR/runs.jsonl" | base64 -w 0; echo; echo "=== RUNS END"
echo "=== EVERY BEGIN"
grep -v -P '\t(GoCache|NodeModules)\t' "$TMPDIR/every.tsv" | sed -E 's/[0-9a-fA-F]{64}/KEY/g; s/([gG][oO]-[bB][uU][iI][lL][dD])[0-9]+/\1N/g; s/[0-9]{6,}/N/g' |
  LC_ALL=C sort | uniq -c | sed -E 's/^ *([0-9]+) /\1\t/' | gzip -9c | base64 -w 0; echo; echo "=== EVERY END"
exit $code
