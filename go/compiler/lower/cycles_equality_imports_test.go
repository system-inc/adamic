package lower

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
)

// Hold fixture dependencies independently of compiler_inputs.Lowering(): today's
// broad "internal" compiler input must not mask a missing module input. The
// parser witness imports modules far from its own folder, which only the walk of
// its imports finds. Mutant: that walk's files left out, and an edit to grammar.ts
// or tokens.ts keeps the witness's key.
func TestCycleEqualityProgramInputsTrackImportedModules(test *testing.T) {
	test.Parallel()
	for _, imported := range []struct{ path, module string }{
		{"go/tests/oracle/testdata/program_region/parse.a", "go/tests/oracle/testdata/program_region/context.a"},
		{"go/progress/drivers/parser/witness.a", "go/progress/drivers/parser/witness.a"},
		{"go/progress/drivers/parser/witness.a", "go/tests/oracle/testdata/program_region/parser/grammar.ts"},
		{"go/progress/drivers/parser/witness.a", "go/tests/oracle/testdata/program_region/scanner/tokens.ts"},
	} {
		files := cycleEqualityProgramFiles(test, imported.path)
		key := func(root string) (string, error) {
			return build_cache.Key(root, build_cache.Inputs{Name: "cycle-equality-import-control", Files: files})
		}
		if checkKeyError := compiler_inputs.CheckKeyMovesWith(imported.module, files, key); checkKeyError != nil {
			test.Errorf("%s: %v", imported.path, checkKeyError)
		}
	}
}
