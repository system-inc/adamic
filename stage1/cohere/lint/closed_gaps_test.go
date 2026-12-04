package lint

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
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

// closedGaps are the gaps the compiler has closed, each with what Node prints for it.
var closedGaps = []struct{ file, answer string }{
	{"1_nested_constructor.ts", "1\n"},
	{"3_numeric_or.ts", "2\n"},
	{"2_optional_index.ts", "1\n"},
	{"4_last_index_position.ts", "1\n"},
}

// Gaps the compiler has closed: each lowers now, and native (sanitized) and the JavaScript backend
// print what Node prints. `GAPS.md` keeps the history. Each gap's sanitized build is a keyed product, built ahead by
// its TestProduct_ClosedGap test and by nothing else, so this test compiles no C (#mq768wp, Loom's build
// law): built here, the builds were 10.0 to 13.6 s each of a unit's 8-CPU share (Home's unit 1 of 4a769ad6's run,
// Oct 19), and the lowering and both Node runs are about a second.
func TestClosedGaps(test *testing.T) {
	test.Parallel()
	for _, probe := range closedGaps {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join("gaps", probe.file))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			runner, absolutePathError := filepath.Abs(filepath.Join(repository, "oracle/node.mjs"))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			if answer := execute(
				test,
				"",
				"node",
				"--disable-warning=ExperimentalWarning",
				runner,
				path,
			); string(answer.output) != probe.answer {
				test.Fatalf("Node prints %q, want %q", answer.output, probe.answer)
			}
			lowered, closedGapLoweredError := closedGapLowered(probe.file)
			if closedGapLoweredError != nil {
				test.Fatalf("closed gap stopped lowering: %v", closedGapLoweredError)
			}
			binary := filepath.Join(closedGapNative(test, probe.file), "gap")
			if got := execute(test, "", binary); string(got.output) != probe.answer {
				test.Fatalf("native prints %q, Node %q", got.output, probe.answer)
			}
			emitted := filepath.Join(test.TempDir(), "gap.mjs")
			if writeError := os.WriteFile(emitted, []byte(javascript.JavaScript(lowered)), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			if got := execute(
				test,
				"",
				"node",
				"--disable-warning=ExperimentalWarning",
				runner,
				emitted,
			); string(got.output) != probe.answer {
				test.Fatalf("JavaScript backend prints %q, Node %q", got.output, probe.answer)
			}
		})
	}
}

// Not parallel: native.Build writes the shared adamic/runtime and adamic/units caches and native.runtimeBuilds map.
func TestProduct_ClosedGapNestedConstructor(test *testing.T) {
	build_cache.RequireArtifacts(
		test,
		closedGapNative(test, "1_nested_constructor.ts"),
		build_cache.Artifact{Name: "gap"},
	)
}

// Not parallel: native.Build writes the shared adamic/runtime and adamic/units caches and native.runtimeBuilds map.
func TestProduct_ClosedGapNumericOr(test *testing.T) {
	build_cache.RequireArtifacts(
		test,
		closedGapNative(test, "3_numeric_or.ts"),
		build_cache.Artifact{Name: "gap"},
	)
}

// Not parallel: native.Build writes the shared adamic/runtime and adamic/units caches and native.runtimeBuilds map.
func TestProduct_ClosedGapOptionalIndex(test *testing.T) {
	build_cache.RequireArtifacts(
		test,
		closedGapNative(test, "2_optional_index.ts"),
		build_cache.Artifact{Name: "gap"},
	)
}

// Not parallel: native.Build writes the shared adamic/runtime and adamic/units caches and native.runtimeBuilds map.
func TestProduct_ClosedGapLastIndexPosition(test *testing.T) {
	build_cache.RequireArtifacts(
		test,
		closedGapNative(test, "4_last_index_position.ts"),
		build_cache.Artifact{Name: "gap"},
	)
}

// closedGapNative is the gap file built natively under the sanitizer: lowered in this process, then compiled
// by clang. The compiler lowering it is linked into this test binary, where no trace sees it read, so its key names the
// compiler's paths (compiler_inputs.Lowering) beside the gap and this file, which holds the build.
func closedGapNative(test *testing.T, file string) string {
	test.Helper()
	options := native_runtime.Options{Sanitize: true}
	flags := append(
		[]string{"load.Load(" + file + ")", "lower.Lower", "native.C", fmt.Sprintf("options=%+v", options)},
		native_runtime.Flags(options)...,
	)
	// native.Build splits by ADAMIC_NATIVE_SPLIT when its options don't, so the switch is an input.
	flags = append(flags, "ADAMIC_NATIVE_SPLIT="+os.Getenv("ADAMIC_NATIVE_SPLIT"))
	inputs := build_cache.Inputs{
		Name: "lint-closed-gap-" + strings.TrimSuffix(file, ".ts") + "-sanitized",
		Files: append(
			compiler_inputs.Lowering(),
			"stage1/cohere/lint/gaps/"+file,
			"stage1/cohere/lint/closed_gaps_test.go",
		),
		Flags:     flags,
		Toolchain: []string{runtime.Version(), runtime.GOOS, runtime.GOARCH, build_cache.CompilerReport("clang")},
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		lowered, closedGapLoweredError := closedGapLowered(file)
		if closedGapLoweredError != nil {
			return closedGapLoweredError
		}
		return native.Build(native.C(lowered), filepath.Join(directory, "gap"), options)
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
