package lower

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
)

// Hold fixture dependencies independently of compiler_inputs.Lowering(): today's
// broad "internal" compiler input must not mask a missing module input. The
// parser witness imports modules far from its own folder. Mutant: program_region
// left out of the list, and an edit to grammar.ts or tokens.ts keeps the key.
func TestCycleEqualityProgramInputsTrackImportedModules(test *testing.T) {
	test.Parallel()
	key := func(root string) (string, error) {
		return build_cache.Key(root, build_cache.Inputs{
			Name:  "cycle-equality-import-control",
			Files: cycleEqualityPrograms(),
		})
	}
	for _, module := range []string{
		"go/progress/drivers/parser/witness.a",
		"go/tests/oracle/testdata/program_region/context.a",
		"go/tests/oracle/testdata/program_region/parser/grammar.ts",
		"go/tests/oracle/testdata/program_region/scanner/tokens.ts",
	} {
		checkKeyError := compiler_inputs.CheckKeyMovesWith(module, cycleEqualityPrograms(), key)
		if checkKeyError != nil {
			test.Error(checkKeyError)
		}
	}
}
