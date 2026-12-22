package runtime_products

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/native/agreement_products"
)

// The lower agreement C moves with a Go module of the compiler that lowers it and with the compiler's own files.
// Mutant: the compiler held by its files and tools alone, and an edit to go.sum keeps the key.
func TestTheAgreementCIsKeyedByTheCompilerThatLowersIt(test *testing.T) {
	test.Parallel()
	adamic, goBuildInInputsError := build_cache.GoBuildInInputs("", "adamic", "./go/command/adamic", nil, nil)
	if goBuildInInputsError != nil {
		test.Fatal(goBuildInInputsError)
	}
	files := append([]string{"go/compiler/native/agreement_products", "go.mod", "go.sum"}, adamic.Files...)
	for _, file := range []string{"go.sum", "go/command/adamic/main.go"} {
		if checkKeyError := compiler_inputs.CheckKeyMovesWith(file, files, func(root string) (string, error) {
			inputs, inputsError := agreement_products.CInputs(root)
			if inputsError != nil {
				return "", inputsError
			}
			return build_cache.Key(root, inputs)
		}); checkKeyError != nil {
			test.Error(checkKeyError)
		}
	}
}
