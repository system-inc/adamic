package typescript_printer

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/stage1/cohere/typescript_printer/oracles"

	"github.com/system-inc/adamic/internal/load"
)

// A family's lowered product names everything its lowering reads: every repository source the loader reads for main.ts
// and statementsMain.ts, imports' imports included, is under printerGateLoweredFiles, and nothing it declares holds
// cohere/libraries/typescript_go/tsc/testdata or names cohere whole. A bundled library and the prelude are compiled
// into the binary, so the compiler's inputs key them. Keying builds nothing. Mutant: stage1/typescript dropped from the
// files (the parser and scanner the port imports go unkeyed).
func TestPrinterGateLoweredKeyCoversWhatItReads(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs(oracles.Repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	declared := printerGateLoweredFiles()
	for _, input := range declared {
		if baselines := "cohere/libraries/typescript_go/tsc/testdata"; baselines == input ||
			strings.HasPrefix(baselines, input+"/") {
			test.Fatalf("the lowered products' key declares %s, which holds %s", input, baselines)
		}
	}
	for _, entry := range []string{"main.ts", "statementsMain.ts"} {
		program, loadError := load.Load([]string{filepath.Join(root, "stage1/cohere/typescript_printer", entry)})
		if loadError != nil {
			test.Fatalf("%s: %v", entry, loadError)
		}
		sources, compiledIn := map[string]bool{}, 0
		for _, file := range program.CompilerProgram().GetSourceFiles() {
			name := string(file.FileName())
			if strings.HasPrefix(name, "bundled://") || strings.HasPrefix(name, "/adamic-prelude/") {
				compiledIn++
				continue
			}
			relative, relativePathError := filepath.Rel(root, name)
			if relativePathError != nil ||
				relative == ".." ||
				strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				test.Fatalf("%s reads %s, outside the repository", entry, name)
			}
			sources[filepath.ToSlash(relative)] = true
		}
		if gaps := compilerInputGaps(declared, sources); len(gaps) > 0 {
			test.Fatalf("lowering %s reads files the lowered product's key misses: %s", entry, strings.Join(gaps, ", "))
		}
		test.Logf("%s: %d repository source files, each keyed, and %d compiled in", entry, len(sources), compiledIn)
	}
}
