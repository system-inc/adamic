package assertions

import (
	"context"
	"fmt"
	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/compiler_inputs"
	_ "github.com/system-inc/adamic/internal/compiler_job_server"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"testing"
)

// The standalone owned profile's sanitized and release builds are keyed products, built ahead by these two tests and
// by nothing else, so no unit compiles C (#tze35sy, Loom's build law). Built inside a test, the sanitized build reached
// 73.1 s and the release build 61.5 s cold on a loaded tree (chg_s6f10de9, Oct 18), past the 60-second law. Timed on a
// drained Pupa, each phase alone: load and lower about 1 s, the sanitized build 18 to 19 s, the release build 8 to 9 s,
// the JavaScript 0.02 s.

// Not parallel: native.Build writes the shared adamic/runtime and adamic/units caches and native.runtimeBuilds map.
func TestProduct_NoUnsafeOptionalChainingProfileSanitized(test *testing.T) {
	build_cache.RequireArtifacts(
		test,
		profileNative(test, native_runtime.Options{Sanitize: true}),
		build_cache.Artifact{Name: "native"},
	)
}

// Not parallel: native.Build writes the shared adamic/runtime and adamic/units caches and native.runtimeBuilds map.
func TestProduct_NoUnsafeOptionalChainingProfileRelease(test *testing.T) {
	build_cache.RequireArtifacts(
		test,
		profileNative(test, native_runtime.Options{}),
		build_cache.Artifact{Name: "native"},
	)
}

func TestNoUnsafeOptionalChainingProfileEmitsJavaScript(test *testing.T) {
	test.Parallel()
	lowered, profileLoweredError := profileLowered()
	if profileLoweredError != nil {
		test.Fatal(profileLoweredError)
	}
	if writeError := os.WriteFile(
		filepath.Join(test.TempDir(), "emitted.mjs"),
		[]byte(javascript.JavaScript(lowered)),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	test.Log("standalone profile: emitted JavaScript compiled")
}

// profileRule is this rule's directory under stage1/cohere/lint/rules, which names its products.
const profileRule = "no-unsafe-optional-chaining"

// profileNative is the profile built natively with options: lowered in this process, then compiled by clang. The
// compiler lowering it is linked into this test binary, where no trace sees it read, so its key names the compiler's
// paths (compiler_inputs.Lowering) beside the profile's own sources.
func profileNative(test *testing.T, options native_runtime.Options) string {
	test.Helper()
	build := "release"
	if options.Sanitize {
		build = "sanitized"
	}
	flags := append(
		[]string{"load.Load(profile.a)", "lower.Lower", "native.C", fmt.Sprintf("options=%+v", options)},
		native_runtime.Flags(options)...,
	)
	// native.Build splits by ADAMIC_NATIVE_SPLIT when its options don't, so the switch is an input.
	flags = append(flags, "ADAMIC_NATIVE_SPLIT="+os.Getenv("ADAMIC_NATIVE_SPLIT"))
	inputs := build_cache.Inputs{
		Name:      "lint-rule-profile-" + profileRule + "-" + build,
		Files:     append(compiler_inputs.Lowering(), profileSources(test)...),
		Flags:     flags,
		Toolchain: []string{runtime.Version(), runtime.GOOS, runtime.GOARCH, build_cache.CompilerReport("clang")},
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		lowered, profileLoweredError := profileLowered()
		if profileLoweredError != nil {
			return profileLoweredError
		}
		return native.Build(native.C(lowered), filepath.Join(directory, "native"), options)
	})
}

// profileImport is a relative module specifier a source imports or re-exports from. A bare one ('adamic') is the
// standard library, which is the compiler's own (internal/).
var profileImport = regexp.MustCompile(`(?:from|import)\s+['"](\.[^'"]*)['"]`)

// profileSources is every file the profile's lowering reads beyond the compiler, relative to the repository root: this
// file, profile.a and everything it imports, followed import by import.
func profileSources(test *testing.T) []string {
	test.Helper()
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	entry, absolutePathError := filepath.Abs("profile.a")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	seen := map[string]bool{filepath.Join(root, "stage1/cohere/lint/rules", profileRule, "build_test.go"): true}
	pending := []string{entry}
	// profile.a's imports, followed here and by load.Load in profileLowered, reach these files outside this package.
	// Reads: stage1/cohere/lint/context.ts
	// Reads: stage1/cohere/lint/finding.ts
	// Reads: stage1/cohere/lint/settings.ts
	// Reads: stage1/cohere/lint/suggestion_edit.a
	// Reads: stage1/cohere/lint/suggestions.a
	// Reads: stage1/typescript/parser/grammar.ts
	// Reads: stage1/typescript/parser/jsx.ts
	// Reads: stage1/typescript/parser/lookahead.ts
	// Reads: stage1/typescript/parser/nodes.ts
	// Reads: stage1/typescript/parser/parser.ts
	// Reads: stage1/typescript/parser/statements.ts
	// Reads: stage1/typescript/scanner/characters.ts
	// Reads: stage1/typescript/scanner/scanner.ts
	// Reads: stage1/typescript/scanner/tokens.ts
	for len(pending) > 0 {
		path := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[path] {
			continue
		}
		seen[path] = true
		source, readError := os.ReadFile(path)
		if readError != nil {
			test.Fatal(readError)
		}
		for _, match := range profileImport.FindAllStringSubmatch(string(source), -1) {
			pending = append(pending, filepath.Join(filepath.Dir(path), match[1]))
		}
	}
	var sources []string
	for path := range seen {
		relative, relativePathError := filepath.Rel(root, path)
		if relativePathError != nil {
			test.Fatal(relativePathError)
		}
		sources = append(sources, filepath.ToSlash(relative))
	}
	sort.Strings(sources)
	return sources
}

// profileLowered loads and lowers profile.a, about a second.
func profileLowered() (*ir.Program, error) {
	entry, absolutePathError := filepath.Abs("profile.a")
	if absolutePathError != nil {
		return nil, absolutePathError
	}
	program, loadError := load.Load([]string{entry})
	if loadError != nil {
		return nil, loadError
	}
	return lower.Lower(context.Background(), program)
}
