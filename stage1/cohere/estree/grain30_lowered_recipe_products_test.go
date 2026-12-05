package estree

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
)

const testRecoveryLoweredRecipeShards = 1

// ADAMIC_TEST_SHARD=i/n selects shards by index modulo n; unset runs all.
// Independently lower the same source at different private paths, so removing
// those paths from the product key is justified by the actual C and JS bytes.
func TestRecoveryLoweredRecipe(test *testing.T) {
	test.Parallel()
	setup := beginRecoverySetup(test)
	defer setup.report(test)
	products := []string{estreeLoweredRecipeProduct(test, 0), estreeLoweredRecipeProduct(test, 1)}
	shards := partitionRecovery(
		test,
		recoveryCases("lowering-recipe", []string{"independent-source-paths"}),
		testRecoveryLoweredRecipeShards,
	)
	runRecoveryShards(test, shards, func(test *testing.T, _ int, _ []recoveryCase) {
		for _, name := range []string{"port.c", "port.mjs"} {
			firstProduct, readError := os.ReadFile(filepath.Join(products[0], name))
			if readError != nil {
				test.Fatal(readError)
			}
			secondProduct, readError := os.ReadFile(filepath.Join(products[1], name))
			if readError != nil {
				test.Fatal(readError)
			}
			if !bytes.Equal(firstProduct, secondProduct) {
				test.Fatalf("%s differs across source paths", name)
			}
		}
	})
}

func estreeLoweredRecipeProduct(test *testing.T, index int) string {
	test.Helper()
	setup := beginRecoverySetup(test)
	main := estreeMainPath(test)
	path := main
	if index == 1 {
		const anchor = "(scanner.flags & 1) === 0 &&\n        (token"
		path = mutantPort(test, "sourceLookahead.ts", anchor, anchor)
	}
	inputs := recoveryCacheInputs(test, path)
	inputs.Name = []string{"estree-lowering-proof-a", "estree-lowering-proof-b"}[index]
	inputs.Files = append(inputs.Files, "stage1/cohere/estree/grain30_lowered_recipe_products_test.go")
	return setup.recoveryProduct(test, inputs, func(dir string) error {
		program, loadError := load.Load([]string{path})
		if loadError != nil {
			return loadError
		}
		ir, lowerError := lower.Lower(context.Background(), program)
		if lowerError != nil {
			return lowerError
		}
		if writeError := os.WriteFile(filepath.Join(dir, "port.c"), []byte(native.C(ir)), 0o644); writeError != nil {
			return writeError
		}
		return os.WriteFile(filepath.Join(dir, "port.mjs"), []byte(javascript.JavaScript(ir)), 0o644)
	})
}

func TestProduct_EstreeLoweredRecipeA(test *testing.T) {
	test.Parallel()
	estreeLoweredRecipeProduct(test, 0)
}
func TestProduct_EstreeLoweredRecipeB(test *testing.T) {
	test.Parallel()
	estreeLoweredRecipeProduct(test, 1)
}
