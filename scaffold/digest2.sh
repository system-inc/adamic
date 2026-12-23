#!/usr/bin/env bash
# Vet, the changed tests, and the digests the recipe list lacks. Never landed.
source go/setup/sandboxed-job.sh || exit 1
go vet ./go/compiler/build_cache/ ./go/compiler/native/runtime_products/ || exit 1
go test -count=1 -run 'Wasi|Sysroot|Setting|Bindings|Folder|Link' ./go/compiler/build_cache/ 2>&1 | cut -c1-600 | tail -60; go test -count=1 -v -run TestEveryRecipeThatBuildsForWasiNamesItsTarget ./go/compiler/build_cache/ | grep builds
cat > /tmp/digest_test.go <<'GO'
package product_recipes
import ("testing";"path/filepath")
func TestScaffoldDigests(t *testing.T){ r,_:=filepath.Abs(filepath.Join("..","..","..","..")); all,e:=Recipes(r); if e!=nil {t.Fatal(e)}; for _,x:=range all { if x.Function=="TestNoSettingAnArchiveSaysMissesReaches" { t.Log(x.Package,x.Function,x.Digest) } } }
GO
printf '{"Replace":{"%s/go/command/steward/product_recipes/scaffold_digest_test.go":"/tmp/digest_test.go"}}' "$(pwd -P)" > /tmp/overlay.json
go test -count=1 -v -overlay /tmp/overlay.json -run '^TestScaffoldDigests$' ./go/command/steward/product_recipes/ | grep digest_test
