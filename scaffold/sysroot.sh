#!/usr/bin/env bash
# What the WASI sysroot weighs and what says its release. Never landed.
set -u
echo "WASI_SYSROOT=$WASI_SYSROOT tools=${ADAMIC_TOOLS:-}"; ls -la "$WASI_SYSROOT" "$WASI_SYSROOT/../.."; readlink -f "$WASI_SYSROOT"
du -sLh "$WASI_SYSROOT"; find -L "$WASI_SYSROOT" -type f | wc -l; find "$WASI_SYSROOT" -type l | wc -l; find "$WASI_SYSROOT" -type l | head
for f in "$WASI_SYSROOT"/VERSION "$WASI_SYSROOT"/../../VERSION; do echo "== $f"; head -20 "$f"; done
for i in 1 2 3; do /usr/bin/time -f '%e s' bash -c 'find -L "$WASI_SYSROOT" -type f -print0 | sort -z | xargs -0 sha256sum | sha256sum'; done
cat > "$TMPDIR/hash_test.go" <<'GO'
package main
import ("testing";"os";"io/fs";"path/filepath";"crypto/sha256";"fmt";"time")
func TestHash(t *testing.T){ for range 3 { b:=time.Now(); h:=sha256.New(); n:=0; size:=0
 filepath.WalkDir(os.Getenv("WASI_SYSROOT"),func(p string,e fs.DirEntry,_ error)error{ if e.Type().IsRegular(){ c,_:=os.ReadFile(p); fmt.Fprintf(h,"%q %x\n",p,sha256.Sum256(c)); n++; size+=len(c)}; return nil}); fmt.Println(n,size,time.Since(b)) } }
GO
(cd "$TMPDIR" && go test -count=1 -v hash_test.go)
echo "=== mtimes"; stat -c '%y %n' "$WASI_SYSROOT" "$WASI_SYSROOT/../../bin/clang"
