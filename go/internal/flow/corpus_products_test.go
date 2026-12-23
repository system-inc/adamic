package flow

import (
	"context"
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/internal/apple_imports"
)

// flowCorpusRemainderInputs keys the stored lowering of the program at path by the compiler and by the program itself,
// each file it is loaded from (apple_imports.ProgramFiles). A unit reads the lowering and never the program, so a
// lowering kept past an edit to its program would be judged in its place.
func flowCorpusRemainderInputs(test *testing.T, path string) build_cache.Inputs {
	test.Helper()
	program, programFilesError := apple_imports.ProgramFiles("../../..", path)
	if programFilesError != nil {
		test.Fatal(programFilesError)
	}
	return build_cache.Inputs{
		Name:      "flow corpus lowering " + filepath.ToSlash(path),
		Files:     append(append(compiler_inputs.Lowering(), "dedication"), program...),
		Modules:   build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
		Toolchain: []string{runtime.Version()},
	}
}

// Mutant: the program's files taken out of the inputs, and an edit to either program keeps the key.
func TestAFlowCorpusLoweringIsKeyedByItsProgram(test *testing.T) {
	test.Parallel()
	for path, edited := range map[string][]string{
		"../../tests/oracle/testdata/closures.a": {"go/tests/oracle/testdata/closures.a"},
		"../../tests/oracle/testdata/modules/main.a": {
			"go/tests/oracle/testdata/modules/main.a",
			"go/tests/oracle/testdata/modules/counter.a",
		},
	} {
		inputs := flowCorpusRemainderInputs(test, path)
		for _, file := range edited {
			key := func(root string) (string, error) { return build_cache.Key(root, inputs) }
			if checkKeyError := compiler_inputs.CheckKeyMovesWith(
				file,
				slices.Clone(inputs.Files),
				key,
			); checkKeyError != nil {
				test.Errorf("%s: %v", path, checkKeyError)
			}
		}
	}
}

func flowCorpusRemainderProduct(test *testing.T, path string, build bool) string {
	test.Helper()
	inputs := flowCorpusRemainderInputs(test, path)
	if !build {
		directory, builtAheadError := build_cache.BuiltAhead(
			inputs,
			fmt.Errorf("flow corpus lowering not built ahead; run TestProduct_FlowCorpusRemainder tests first"),
		)
		if builtAheadError != nil {
			test.Fatal(builtAheadError)
		}
		return directory
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		absolute, absolutePathError := filepath.Abs(path)
		if absolutePathError != nil {
			return absolutePathError
		}
		source, loadDisplayedError := load.LoadDisplayed([]string{absolute}, build_cache.Relative)
		if loadDisplayedError != nil {
			return loadDisplayedError
		}
		program, lowerError := Lower(context.Background(), source)
		if lowerError != nil {
			return lowerError
		}
		ir.RegisterGob()
		file, createError := os.Create(filepath.Join(directory, "program.gob"))
		if createError != nil {
			return createError
		}
		encodeError := gob.NewEncoder(file).Encode(program)
		closeError := file.Close()
		if encodeError != nil {
			return encodeError
		}
		return closeError
	})
}

func runFlowCorpusRemainderProductsShard(test *testing.T, shard int) {
	for _, path := range flowCorpusRemainderShardPaths(test, shard) {
		// Not parallel: lowering products share compiler inputs, as the shard tests that run these say.
		test.Run(filepath.ToSlash(path), func(test *testing.T) { flowCorpusRemainderProduct(test, path, true) })
	}
}

func installFlowCorpusRemainderProduct(test *testing.T, path string) {
	test.Helper()
	directory := flowCorpusRemainderProduct(test, path, false)
	ir.RegisterGob()
	file, openError := os.Open(filepath.Join(directory, "program.gob"))
	if openError != nil {
		test.Fatal(openError)
	}
	defer func() {
		// The file is only read, so a failed close loses nothing the decode didn't already check; it is still
		// reported, since a close that fails says something about the cache.
		if closeError := file.Close(); closeError != nil {
			test.Error(closeError)
		}
	}()
	var program ir.Program
	if decodeError := gob.NewDecoder(file).Decode(&program); decodeError != nil {
		test.Fatal(decodeError)
	}
	// Declaration positions are metadata; restore their checkout spelling.
	for index := range program.Functions {
		position := &program.Functions[index].Position
		position.File = build_cache.Absolute(position.File)
	}
	absolute, absolutePathError := filepath.Abs(path)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	value, _ := loweredPrograms.LoadOrStore(absolute, &loweredProgram{})
	entry, isEntry := value.(*loweredProgram)
	if !isEntry {
		test.Fatalf("%s: the lowered program cache holds %T", path, value)
	}
	entry.once.Do(func() { entry.program = &program })
}
