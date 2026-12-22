package compiler_census

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// compilerNames are the C compilers a Go file can run by name.
var compilerNames = []string{"clang", "clang++", "cc", "gcc"}

// compilerSites are the functions outside go/compiler/native and go/compiler/native_runtime that name a C compiler,
// each with why it may: every product a test builds by compiling C goes through Build, BuildFlags or BuildTsGo, which
// give clang no absolute path to read. A product site that ran clang itself kept its build directory in a sanitized
// binary's globals, random per build, twice (landable-15's markdown list layout, landable-18's malformed events). A
// version query, build_cache.Tool(name, "--version" or "-v"), with or without a --target= before it, or
// build_cache.CompilerReport(name), passes without a reason (versionQuery).
var compilerSites = map[string]string{
	"go/performance/apple/run.go:main":                                              "compiles the Objective-C benchmark witness into a scratch directory; Adamic products use native.BuildApple",
	"go/command/adamic_apple_bindings/main.go:run":                                  "selects clang for SDK header inspection and binding generation; builds no executable product",
	"go/internal/apple/generate/generate_test.go:clangPath":                         "finds clang for fixture header syntax and AST inspection; builds no executable product",
	"go/internal/apple/generate/sdk.go:FromSdk":                                     "resolves the SDK clang for header AST inspection and binding generation; builds no executable product",
	"go/internal/apple/generate/sdk.go:CheckSdk":                                    "syntax-checks generated binding declarations against SDK headers; builds no executable product",
	"go/internal/apple/generate/platform_test.go:TestSdkGeneratorFailureIsOrdinary": "writes a fake xcrun and a fake clang that fail, to show a generator failure stays an ordinary error; compiles nothing",
	"go/internal/apple/witness_test.go:TestProgramsAgreeWithTheirWitnesses":         "compiles independent Objective-C witnesses into t.TempDir(); Adamic programs use native.BuildApple",
	"go/internal/benchmark/benchmark.go:BuildReaper":                                "compiles the reaper, the process bench and go/command/adamic_performance measure every program through, for the host's triple into a scratch directory; a measuring tool that must carry none of native's runtime or flags, never a product",
	"go/internal/benchmark/benchmark_test.go:TestPeakIsTheProgramsOwn":              "checks clang is installed before calling BuildReaper, which names its target; compiles nothing itself",

	"go/internal/worker/json_decode_test.go:runWorkerDecodeJsonShard": "checks clang is installed; reads native and Worker fixture inputs built ahead by the JSON products",
	"go/internal/worker/json_encode_test.go:runWorkerEncodeJsonShard": "checks clang is installed; reads native and Worker fixture inputs built ahead by the JSON products",

	"go/tests/oracle/release_stack_test.go:reservationProbe":                                      "compiles the isolated stack constructor probe in a scratch directory, never a product",
	"go/internal/fuzz/confirm_test.go:TestFindingReproducesAlone":                                 "names clang as a fixture failure stage; compiles nothing",
	"go/internal/fuzz/confirm_test.go:flakyCheckout":                                              "writes fixture tools that simulate failed executions; compiles nothing",
	"go/performance/run.go:describeMachine":                                                       "prints clang's version for a benchmark's header; compiles nothing",
	"go/command/adamic_admission_delta/main.go:run":                                               "checks clang resolves before any native observation, so a missing toolchain is a void, not a red; compiles nothing",
	"go/command/adamic_admission_delta/agreement.go:runAgreement":                                 "checks clang resolves before the agreement mode runs any program natively, so a missing toolchain is a void, not a red, as the delta's run does; compiles nothing",
	"go/command/adamic_gate/main.go:buildFlags":                                                   "records clang's version in a gate's machine line; compiles nothing",
	"go/command/adamic/main.go:clangVersion":                                                      "runs clang --version only, to name it in adamic --version's bug-report line; compiles nothing",
	"go/command/adamic/command_guards_test.go:TestVersionNamesCommitGoAndClang":                   "runs clang --version only, to read the line adamic --version should print; compiles nothing",
	"go/compiler/bridge/typescript_go/products_test.go:buildBridgeProduct":                        "bridge's own C test driver, compiled from the repository by relative names with its compilation directory named \".\"",
	"go/progress/reports/decode-ascii/build.go:run":                                               "a report tool run by hand, never a product",
	"go/command/adamic_gate/resume.go:executionIdentity":                                          "asks clang for its resource directory, to name the machine; compiles nothing",
	"go/command/adamic_test262/cache.go:resolveTools":                                             "resolves the clang test262's runner runs and its own cache is keyed by; compiles nothing",
	"go/command/adamic_test262/corpus_test.go:TestMiniRunner":                                     "skips when clang is missing; compiles nothing",
	"go/command/adamic_test262/engine.go:attempt":                                                 "test262's runner links each case into its own run directory, never a product",
	"go/command/adamic_test262/run_test.go:TestProgramCpuDeadline":                                "compiles a fixture into a t.TempDir(), never a product",
	"go/compiler/build_cache/precise_machine_test.go:TestWhatABuildReadsOfTheMachineIsKeyed":      "a fake system directory's cc link, a path in a trace; nothing runs",
	"go/compiler/build_cache/precise_test.go:TestWhatABuildOnlyLooksForOrRunsThroughALinkIsKeyed": "a fake tools directory's clang script, run through a link in a trace; nothing compiles",
	"go/compiler/toolchain/toolchain_test.go:TestAToolsCompilersAreClangUnlessTheCallerNamesOne":  "checks Env names clang and clang++ as CC and CXX; compiles nothing",
	"go/compiler/lower/agree_test.go:TestNativeAgreementLeanBuildIsBuildsBytes":                   "finds the clang native.Build runs, to hand native.BuildLean that one by its path and prove the lean binary is Build's bytes; compiles through native alone",
	"go/internal/fuzz/checkout.go:tryFile":                                                        "the fuzzer compiles each case into its own scratch directory, never a product",
	"go/tests/oracle/runtimes_test.go:TestARuntimeProductKeyIsTheSameThroughEitherLink":           "finds clang to reach it through two links and key a runtime; compiles nothing",
	"go/tests/oracle/counts_test.go:countKeptMeasurements":                                        "resolves clang to key the kept count product by its version report; compiles nothing",
	"go/tests/oracle/jobserver_test.go:TestTheJobserverNeverReachesTheEmittedCOrClang":            "finds the real clang its runs' wrappers hand on to; compiles nothing itself",
	"go/tests/oracle/jobserver_test.go:jobserverRun":                                              "puts a recording wrapper named clang before the real one in a run's own tools directory, so the jobserver proof sees every command native.Build runs; compiles nothing itself",
	"go/tests/oracle/wasi_test.go:TestWasiRunnerCatchesMutants":                                   "the WASI SDK's clang, into a t.TempDir(), never a product",

	// build_cache's compiler report tests read a real clang's version under a cross triple (#5xsd2ha).
	"go/compiler/build_cache/compiler_report_test.go:compilerReportBuild":                                       "finds the real clang whose version report a test reads under a cross triple, with that triple's config beside it or named; compiles nothing",
	"go/compiler/build_cache/compiler_report_test.go:TestACompilerReportReadsTheBuildsTriplesConfigBesideClang": "hard links or copies clang beside a config to read its version report there; compiles nothing",
}

// Every Go file outside go/compiler/native and go/compiler/native_runtime, which compile through their own functions,
// that names a C compiler does so in a function compilerSites gives a reason for: a new product site that runs clang
// itself reds here, where a grep for one call shape let the second one through (#rmmw95x). Each reason is a judgment,
// so a new site is one someone made. A listed function that no longer names a compiler reds too, so the list says what
// is.
// Mutants: a hand-rolled clang call in a product; a stale entry.
func TestEveryCCompilerRunsThroughNative(test *testing.T) {
	test.Parallel()
	// Reads: *.go
	root, absolutePathError := filepath.Abs(filepath.Join("..", "..", ".."))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	seen := map[string]bool{}
	var unlisted []string
	// The walk lists every folder, so a file added or removed anywhere moves the key.
	// Reads paths: *
	walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativePathError := filepath.Rel(root, path)
		if relativePathError != nil {
			return relativePathError
		}
		relative = filepath.ToSlash(relative)
		if entry.IsDir() {
			if relative == "libraries/cohere" ||
				relative == "go/compiler/native" ||
				relative == "go/compiler/native_runtime" ||
				relative == "go/internal/compiler_census" ||
				entry.Name() == "testdata" ||
				entry.Name() == "node_modules" ||
				strings.HasPrefix(entry.Name(), ".") && relative != "." {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(relative, ".go") {
			return nil
		}
		files := token.NewFileSet()
		parsed, parseFileError := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		if parseFileError != nil {
			return parseFileError
		}
		for _, declaration := range parsed.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil {
				continue
			}
			site := relative + ":" + function.Name.Name
			ast.Inspect(function.Body, func(node ast.Node) bool {
				if call, ok := node.(*ast.CallExpr); ok && versionQuery(call) {
					return false
				}
				literal, ok := node.(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					return true
				}
				if value, unquoteError := strconv.Unquote(
					literal.Value,
				); unquoteError == nil && slices.Contains(compilerNames, value) {
					if _, listed := compilerSites[site]; listed {
						seen[site] = true
					} else {
						unlisted = append(unlisted, files.Position(literal.Pos()).String()+" in "+function.Name.Name)
					}
				}
				return true
			})
		}
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	for _, place := range unlisted {
		test.Errorf(
			"%s names a C compiler: build a product's C through native.Build, BuildFlags or BuildTsGo, or list the function in compilerSites with why it may",
			strings.TrimPrefix(place, root+"/"),
		)
	}
	for site := range compilerSites {
		if !seen[site] {
			test.Errorf("compilerSites lists %s, which names no C compiler now: take it off", site)
		}
	}
}

// targetedSites are compilerSites' sites that compile a program at runner time, a scratch directory's or test262's:
// each names its target (#5xsd2ha), the build's triple through native_runtime.Flags or SourceFlags or native.LinkFlags,
// which resolve it, or native_runtime.ResolveTarget for a --target of its own, and a `WASI` module's by its literal
// --target=wasm32-wasi.
var targetedSites = []string{
	"go/performance/apple/run.go:main",
	"go/internal/apple/witness_test.go:TestProgramsAgreeWithTheirWitnesses",
	"go/internal/benchmark/benchmark.go:BuildReaper",
	"go/tests/oracle/release_stack_test.go:reservationProbe",
	"go/command/adamic_test262/engine.go:attempt",
	"go/command/adamic_test262/run_test.go:TestProgramCpuDeadline",
	"go/internal/fuzz/checkout.go:tryFile",
	"go/tests/oracle/wasi_test.go:TestWasiRunnerCatchesMutants",
}

// targetNamers are the calls that give a compile the build's triple: the flags native_runtime and native resolve it in,
// and the resolution itself.
var targetNamers = []string{
	"native_runtime.Flags",
	"native_runtime.SourceFlags",
	"native.LinkFlags",
	"native_runtime.ResolveTarget",
}

// Every site that compiles a program at runner time names its target (#5xsd2ha): its function calls one of
// targetNamers or spells a --target= of its own. A compilerSites entry whose reason says it compiles into a
// test.TempDir() or a scratch directory is one of targetedSites, so a new site of that kind can't skip its triple. The
// census reads the function's body, not the one call clang runs with: it holds that the triple is there to pass, and
// the site's own test that the build it makes runs. Mutants: reservationProbe's --target dropped; a scratch site left
// out of targetedSites.
func TestEveryRunnerTimeCompileNamesItsTarget(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs(filepath.Join("..", "..", ".."))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for site, reason := range compilerSites {
		if (strings.Contains(reason, "t.TempDir()") || strings.Contains(reason, "scratch directory")) &&
			!slices.Contains(targetedSites, site) {
			test.Errorf(
				"%s compiles at runner time (%q) and isn't one of targetedSites, so nothing holds it to its triple",
				site,
				reason,
			)
		}
	}
	for _, site := range targetedSites {
		if _, listed := compilerSites[site]; !listed {
			test.Errorf("targetedSites lists %s, which compilerSites doesn't", site)
			continue
		}
		relative, name, _ := strings.Cut(site, ":")
		parsed, parseFileError := parser.ParseFile(
			token.NewFileSet(),
			filepath.Join(root, filepath.FromSlash(relative)),
			nil,
			parser.SkipObjectResolution,
		)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		named, found := false, false
		for _, declaration := range parsed.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil || function.Name.Name != name {
				continue
			}
			found = true
			ast.Inspect(function.Body, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.SelectorExpr:
					if ident, ok := node.X.(*ast.Ident); ok &&
						slices.Contains(targetNamers, ident.Name+"."+node.Sel.Name) {
						named = true
					}
				case *ast.BasicLit:
					if value, unquoteError := strconv.Unquote(
						node.Value,
					); unquoteError == nil && node.Kind == token.STRING && strings.HasPrefix(value, "--target=") {
						named = true
					}
				}
				return !named
			})
		}
		switch {
		case !found:
			test.Errorf("%s: no function %s", relative, name)
		case !named:
			test.Errorf(
				"%s compiles at runner time and names no target: give clang the build's triple through native_runtime.Flags or SourceFlags, or a --target from native_runtime.ResolveTarget",
				site,
			)
		}
	}
}

// versionQuery is a tool's report for a key, never a compile: build_cache.Tool(name, "--version"), (name, "-v") or
// (name, "-print-..."), the same with a --target= argument before the flag, since a C compiler's report is read under
// the triple its build compiles for (#5xsd2ha), or build_cache.CompilerReport(name), which reads it so.
func versionQuery(call *ast.CallExpr) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if ident, ok := selector.X.(*ast.Ident); !ok || ident.Name != "build_cache" {
		return false
	}
	switch {
	case selector.Sel.Name == "CompilerReport":
		return len(call.Args) == 1
	case selector.Sel.Name != "Tool":
		return false
	case len(call.Args) == 3:
		if !targetArgument(call.Args[1]) {
			return false
		}
	case len(call.Args) != 2:
		return false
	}
	flag, ok := call.Args[len(call.Args)-1].(*ast.BasicLit)
	return ok && (flag.Value == `"--version"` || flag.Value == `"-v"` || strings.HasPrefix(flag.Value, `"-print-`))
}

// targetArgument is a --target= argument: the literal itself, or a literal "--target=" with the triple joined after it.
func targetArgument(argument ast.Expr) bool {
	// expression walks down the left of each + to the literal the argument starts with.
	expression := argument
	for {
		switch node := expression.(type) {
		case *ast.BasicLit:
			value, unquoteError := strconv.Unquote(node.Value)
			return unquoteError == nil && node.Kind == token.STRING && strings.HasPrefix(value, "--target=")
		case *ast.BinaryExpr:
			if node.Op != token.ADD {
				return false
			}
			expression = node.X
		default:
			return false
		}
	}
}

// A compiler's report under its build's triple is still a version query (#5xsd2ha): a --target= before the flag, as a
// literal or "--target=" joined to the triple, or build_cache.CompilerReport. Anything else the call runs is not: a
// compile flag in the target's place, a flag after the target that isn't a report's, a target spelled after another
// word, another package's call. Mutants: targetArgument always false, and the queries naming a target red here; a
// third argument taken without its check, and the compile flag in the target's place reads as a query.
func TestAVersionQueryMayNameItsTarget(test *testing.T) {
	test.Parallel()
	for source, want := range map[string]bool{
		`build_cache.Tool("clang", "--version")`:                                              true,
		`build_cache.Tool("clang", "--target=x86_64-linux-gnu", "--version")`:                 true,
		`build_cache.Tool(request.Compiler, "--target="+request.Options.Target, "--version")`: true,
		`build_cache.Tool(compilerName(resolved), "--target="+resolved.Target, "--version")`:  true,
		`build_cache.CompilerReport("clang")`:                                                 true,
		`build_cache.Tool("clang", "-c", "--version")`:                                        false,
		`build_cache.Tool("clang", "--target="+triple, "-c")`:                                 false,
		`build_cache.Tool("clang", "-o"+"--target=x86_64-linux-gnu", "--version")`:            false,
		`build_cache.Tool("clang", "--target=x86_64-linux-gnu", "--version", "-c")`:           false,
		`exec.Command("clang", "--target=x86_64-linux-gnu", "--version")`:                     false,
		`build_cache.CompilerReport("clang", "-c")`:                                           false,
	} {
		expression, parseExpressionError := parser.ParseExpr(source)
		if parseExpressionError != nil {
			test.Fatal(parseExpressionError)
		}
		call, ok := expression.(*ast.CallExpr)
		if !ok {
			test.Fatalf("%s isn't a call", source)
		}
		if got := versionQuery(call); got != want {
			test.Errorf("versionQuery(%s) is %t, want %t", source, got, want)
		}
	}
}
