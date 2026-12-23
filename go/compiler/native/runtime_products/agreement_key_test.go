package runtime_products

import (
	"crypto/sha256"
	"fmt"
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

// A native agreement binary holds its C by what the C holds and its archive by the key of the archive's product, whose
// key names the system headers. The archive is a stand-in, keyed as any product is. Mutants: the archive not held, and
// no flag names its key; the C left out, and none names it.
func TestAnAgreementNativeHoldsItsArchiveByKeyAndItsCByContent(test *testing.T) {
	test.Parallel()
	root := build_cache.Absolute("<repository>")
	archive := build_cache.Inputs{Name: "archive", Flags: []string{"headers /usr/include/math.h 1"}}
	key, keyError := build_cache.Key(root, archive)
	if keyError != nil {
		test.Fatal(keyError)
	}
	code := []byte("int main(void) { return 0; }\n")
	inputs, inputsError := agreement_products.NativeInputs(root, code, "clang", archive, "")
	if inputsError != nil {
		test.Fatal(inputsError)
	}
	for _, want := range []string{"product archive " + key, fmt.Sprintf("C=%x", sha256.Sum256(code))} {
		if !slices.Contains(inputs.Flags, want) {
			test.Errorf("the native's flags are %q, want %q among them", inputs.Flags, want)
		}
	}
}
