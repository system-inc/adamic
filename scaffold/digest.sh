#!/usr/bin/env bash
# The digest a recipe's row needs, then what the change's own files owe. Never landed.
source go/setup/sandboxed-job.sh || exit 1
cat > "$TMPDIR/digest_test.go" <<'GO'
package product_recipes

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestScaffoldDigests(test *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	all, recipesError := Recipes(root)
	if recipesError != nil {
		test.Fatal(recipesError)
	}
	for _, each := range all {
		if strings.Contains(each.Package, "steward/receipts") {
			test.Log("DIGEST", each.Package, each.Function, each.Digest)
		}
	}
}
GO
printf '{"Replace":{"%s/go/command/steward/product_recipes/scaffold_digest_test.go":"%s/digest_test.go"}}' "$PWD" "$TMPDIR" > "$TMPDIR/overlay.json"
go test -count=1 -v -overlay "$TMPDIR/overlay.json" -run '^TestScaffoldDigests$' ./go/command/steward/product_recipes/ | grep -E 'DIGEST|FAIL|ok'
go vet ./go/command/steward/receipts/... && go test -count=1 ./go/command/steward/receipts/... ./go/command/steward/unit_key/wide_packages/
bash scaffold/proof.sh cohere 2>&1 | grep -E 'findings:|receipts|build_cache/(settle|trace_call)' | cut -c1-300; echo "COHERE READ"
