package printer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/compiler_inputs"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

// closedGaps are the printer's gaps the compiler has closed, each with what Node prints for it.
var closedGaps = []struct{ file, answer string }{
	{"nestedConstructor.ts", "ready\n"},
}

// Gaps the compiler has closed: each lowers now, and native (sanitized) and the JavaScript backend print what Node
// prints. `GAPS.md` keeps the history. Each gap's sanitized build is a keyed product, built ahead by its
// TestProduct_GraphQlPrinterClosedGap test and by nothing else, so this test compiles no C.
func TestPrinterClosedGaps(test *testing.T) {
	test.Parallel()
	for _, probe := range closedGaps {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join("gaps", probe.file))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			if answer := onNode(test, path); answer.exitCode != 0 || string(answer.stdout) != probe.answer {
				test.Fatalf(
					"Node: exit %d, prints %q, want %q, stderr %q",
					answer.exitCode,
					answer.stdout,
					probe.answer,
					answer.stderr,
				)
			}
			program, closedGapLoweredError := closedGapLowered(probe.file)
			if closedGapLoweredError != nil {
				test.Fatalf("closed gap stopped lowering: %v", closedGapLoweredError)
			}
			binary := filepath.Join(closedGapNative(test, probe.file), "gap")
			if got := execute(test, nil, binary); got.exitCode != 0 || string(got.stdout) != probe.answer {
				test.Fatalf(
					"native: exit %d, prints %q, Node %q, stderr %q",
					got.exitCode,
					got.stdout,
					probe.answer,
					got.stderr,
				)
			}
			emitted := filepath.Join(test.TempDir(), "gap.mjs")
			if writeError := os.WriteFile(emitted, []byte(javascript.JavaScript(program)), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			if got := onNode(test, emitted); got.exitCode != 0 || string(got.stdout) != probe.answer {
				test.Fatalf(
					"JavaScript backend: exit %d, prints %q, Node %q, stderr %q",
					got.exitCode,
					got.stdout,
					probe.answer,
					got.stderr,
				)
			}
		})
	}
}

// Not parallel: native.Build writes the shared adamic/runtime and adamic/units caches and native.runtimeBuilds map.
func TestProduct_GraphQlPrinterClosedGapNestedConstructor(test *testing.T) {
	build_cache.RequireArtifacts(
		test,
		closedGapNative(test, "nestedConstructor.ts"),
		build_cache.Artifact{Name: "gap"},
	)
}

// closedGapNative is the gap file built natively under the sanitizer: lowered in this process, then compiled by clang.
// The compiler lowering it is linked into this test binary, where no trace sees it read, so its key names the
// compiler's paths (compiler_inputs.Lowering) beside the gaps, which import each other, and this file, which holds the
// build.
func closedGapNative(test *testing.T, file string) string {
	test.Helper()
	tree, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	var files []string
	for _, input := range compiler_inputs.Lowering() {
		files = append(files, filepath.Join(tree, filepath.FromSlash(input)))
	}
	files = append(files, printerInputFiles(test, "gaps", "closed_gaps_test.go")...)
	options := native_runtime.Options{Sanitize: true}
	flags := append(
		[]string{"load.Load(" + file + ")", "lower.Lower", "native.C", fmt.Sprintf("options=%+v", options)},
		native_runtime.Flags(options)...,
	)
	// native.Build splits by ADAMIC_NATIVE_SPLIT when its options don't, so the switch is an input.
	flags = append(flags, "ADAMIC_NATIVE_SPLIT="+os.Getenv("ADAMIC_NATIVE_SPLIT"))
	return printerBuild(test, printerBuildInputs{
		Name:      "GraphQL printer closed gap " + strings.TrimSuffix(file, ".ts") + " sanitized",
		Files:     files,
		Flags:     flags,
		Toolchain: build_cache.CompilerReport("clang"),
	}, func(directory string) error {
		program, closedGapLoweredError := closedGapLowered(file)
		if closedGapLoweredError != nil {
			return closedGapLoweredError
		}
		return native.Build(native.C(program), filepath.Join(directory, "gap"), options)
	})
}

// closedGapLowered loads and lowers one gap file.
func closedGapLowered(file string) (*ir.Program, error) {
	path, absolutePathError := filepath.Abs(filepath.Join("gaps", file))
	if absolutePathError != nil {
		return nil, absolutePathError
	}
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		return nil, loadError
	}
	return lower.Lower(context.Background(), program)
}
