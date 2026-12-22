#!/usr/bin/env bash
# The digests the recipe list lacks. Never landed.
source go/setup/sandboxed-job.sh || exit 1
go test -count=1 -v -run '^TestEveryProductRecipeNamesTheRunThatCoveredIt$' ./go/command/steward/product_recipes/ 2>&1 | head -40
cat > /tmp/digest_test.go 2>/dev/null <<'GO' || exit 1
package product_recipes
import ("testing";"os";"path/filepath")
func TestScaffoldDigests(t *testing.T){ r,_:=filepath.Abs(filepath.Join("..","..","..","..")); all,e:=Recipes(r); if e!=nil {t.Fatal(e)}; for _,x:=range all { if x.Package=="go/internal/lowered" { t.Log(x.Package,x.Function,x.Digest) } }; _=os.Args }
GO
printf '{"Replace":{"%s/go/command/steward/product_recipes/scaffold_digest_test.go":"/tmp/digest_test.go"}}' "$(pwd -P)" > /tmp/overlay.json
go test -count=1 -v -overlay /tmp/overlay.json -run '^TestScaffoldDigests$' ./go/command/steward/product_recipes/
