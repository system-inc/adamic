#!/usr/bin/env bash
# The digests the list lacks, then the command over a real trace of three small packages. Never landed.
source go/setup/sandboxed-job.sh || exit 1
cat > /tmp/digest_test.go <<'GO'
package product_recipes
import ("testing";"path/filepath";"strings")
func TestScaffoldDigests(t *testing.T){ r,_:=filepath.Abs(filepath.Join("..","..","..","..")); all,e:=Recipes(r); if e!=nil {t.Fatal(e)}; for _,x:=range all { if strings.HasSuffix(x.Package,"/receipts") { t.Log("DIGEST",x.Package,x.Function,x.Digest) } } }
GO
printf '{"Replace":{"%s/go/command/steward/product_recipes/scaffold_digest_test.go":"/tmp/digest_test.go"}}' "$(pwd -P)" > /tmp/overlay.json
go test -count=1 -v -overlay /tmp/overlay.json -run '^TestScaffoldDigests$' ./go/command/steward/product_recipes/ | grep DIGEST
command -v strace zstd || { echo "NO strace or zstd"; exit 0; }
strace -V | head -1
root=$(pwd -P); export ADAMIC_BUILD_CACHE_DIR="$TMPDIR/products"; mkdir -p "$TMPDIR/traces"
git status --porcelain --ignored | head -20
sandboxed_products ./go/internal/regexp/ > "$TMPDIR/settle.log" 2>&1; echo "settle $?"
git ls-files -o > "$TMPDIR/untracked"; wc -l < "$TMPDIR/untracked"
calls='%file,getdents,getdents64,fchdir,clone,clone3,fork,vfork,chdir'
for p in go/command/steward/gate go/internal/regexp go/tests/cohere_settings go/command/adamic_gate; do
  n=$(echo "$p" | tr / _); go test -c -o /dev/null "./$p/" >/dev/null 2>&1
  strace -f -y -s 1048576 -e trace=$calls -o "$TMPDIR/traces/$n.trace" go test -count=1 "./$p/" 2>&1 | tail -2
  zstd -q --rm "$TMPDIR/traces/$n.trace"; ls -la "$TMPDIR/traces/$n.trace.zst" | awk '{print $5}'
done
go build -o "$TMPDIR/count" ./go/command/steward/receipts/cmd/count_receipts || exit 1
"$TMPDIR/count" -root "$root" -commit HEAD -cache "$ADAMIC_BUILD_CACHE_DIR" -untracked "$TMPDIR/untracked" -machine "/usr,/lib,/lib64,/bin,/etc,/opt,/proc,/sys,/dev,$(go env GOROOT),$(go env GOMODCACHE)" -gocache "$(go env GOCACHE)" -temporary "$TMPDIR,/tmp,/run/loom-scratch,${GOTMPDIR:-/tmp}" "$TMPDIR"/traces/*.zst > "$TMPDIR/out.jsonl"; echo "count exit $?"
cut -c1-2500 "$TMPDIR/out.jsonl"; echo "TMPDIR $TMPDIR GOCACHE $(go env GOCACHE) GOTMPDIR ${GOTMPDIR:-} HOME $HOME"
