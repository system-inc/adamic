#!/usr/bin/env bash
# The counting command over a real trace on standard input, whole and with a loss, and no tool named that main lacks.
# Never landed.
source go/setup/sandboxed-job.sh || exit 1
export ADAMIC_BUILD_CACHE_DIR="$TMPDIR/products"; mkdir -p "$TMPDIR/products/local"
[ ! -d .tracked ] || mv .tracked "$TMPDIR/runner-manifest"
package=go/command/steward/safe_directory
go test -c -o /dev/null "./$package/" && go build -o "$TMPDIR/count" ./go/command/steward/receipts/cmd/count_receipts || exit 1
strace -f -y -s 4096 -e trace=%file,getdents64,fchdir,clone,clone3,fork,vfork -o "$TMPDIR/one.trace" go test -count=1 "./$package/" || exit 1
zstd -q "$TMPDIR/one.trace" -o "$TMPDIR/one.zst"
git ls-files -o | grep -v '^scaffold/' > "$TMPDIR/untracked"; : > "$TMPDIR/none.lost"; echo "3 records dropped" > "$TMPDIR/some.lost"
judge() { zstd -dc "$TMPDIR/one.zst" | "$TMPDIR/count" -root "$PWD" -commit HEAD -cache "$TMPDIR/products" -gocache "$(go env GOCACHE)" -untracked "$TMPDIR/untracked" \
  -lost "$1" -machine "/usr,/lib,/lib64,/bin,/etc,/opt,/proc,/sys,/dev,$(go env GOMODCACHE)" -temporary "$TMPDIR,$GOTMPDIR,/tmp"; echo "exit ${PIPESTATUS[*]}"; }
echo "--- whole"; judge "$TMPDIR/none.lost" | cut -c1-900
echo "--- with a loss"; judge "$TMPDIR/some.lost" | cut -c1-900
echo "--- no lost file"; judge "" | cut -c1-300
