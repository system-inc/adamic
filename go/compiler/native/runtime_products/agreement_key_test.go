package runtime_products

import (
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/native/agreement_products"
)

// The lower agreement C holds the key of the compiler that lowers it, as that compiler's own product has it, so it
// moves with a Go module the compiler links (build_cache's TestStageZerosKeyMovesWithTheModulesItReachesAlone). Mutant:
// the compiler held by its files, its flags and its tools, and the key held is another.
func TestTheAgreementCHoldsTheKeyOfTheCompilerThatLowersIt(test *testing.T) {
	test.Parallel()
	root := build_cache.Absolute("<repository>")
	adamic, goBuildInInputsError := build_cache.GoBuildInInputs("", "adamic", "./go/command/adamic", nil, nil)
	if goBuildInInputsError != nil {
		test.Fatal(goBuildInInputsError)
	}
	key, keyError := build_cache.Key(root, adamic)
	if keyError != nil {
		test.Fatal(keyError)
	}
	inputs, inputsError := agreement_products.CInputs(root)
	if inputsError != nil {
		test.Fatal(inputsError)
	}
	if !slices.Contains(inputs.Flags, "product "+adamic.Name+" "+key) {
		test.Errorf("the lower agreement C's flags are %q, none of them the compiler's key %s", inputs.Flags, key)
	}
}
