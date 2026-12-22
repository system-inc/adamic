package ir_test

import (
	"encoding/json"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// x/tools is not a dependency here. go list supplies the module-aware export
// files, built ahead as a product (callTargetExports), and go/types resolves
// selectors, including aliases and embedded fields.
// Entries name a file, enclosing Go function and IR field, so a migrated reader
// cannot leave an unrelated reader in that file exempt. Owners identify the unit
// responsible for routing the remaining analyses. Emission entries are permanent
// while they emit the call; even those must still contain their stated read.
type targetReader struct{ owner, reason string }

// checkCallTargetReaders parses every Go file, tests included, of the four packages it checks.
// Reads: go/internal/flow/*.go
// Reads: go/internal/fresh/*.go
// Reads: go/compiler/lower/*.go
// Reads: go/compiler/native/*.go
var targetReaders = map[string]targetReader{
	"go/compiler/native/region_plan.go:environmentEscapes:CallClosure.Closure": {
		"runtime",
		"follows carrier lifetime during evaluation; target identity comes from ClosureTargets",
	},
	"go/compiler/lower/lowering_library_node_process.go:nodeProcessStorageAbi:CallClosure.Closure": {
		"compiler",
		"inspects the property spelling to validate a possible performance host method ABI, not its function targets",
	},
	"go/compiler/lower/lowering_iterable_views.go:handNextReceiver:CallClosure.Closure": {
		"compiler",
		"inspects the property spelling to recognize a hand-driven next() on a parameter, not its function targets",
	},
	"go/compiler/lower/view_flow.go:closureCallsOf:CallClosure.Closure": {
		"compiler",
		"asks whether a closure value is the callee operand, to tell a direct call of it from an escape; the call's targets come from ClosureTargets",
	},
	"go/compiler/lower/lowering_optional_method_call.go:optionalMethodCall:CallClosure.Closure": {
		"compiler",
		"checks the interface callee it just lowered is a method read, not its function targets",
	},
	"go/compiler/lower/lowering_optional_method_call.go:optionalValueCall:CallClosure.Closure": {
		"compiler",
		"checks the plain callee it just lowered is a function value, not a method read, not its function targets",
	},
	"go/compiler/lower/lowering_view_lazy.go:unemittableCheckedViewRead:CallClosure.Closure": {
		"compiler",
		"finds the checked view read an optional call makes, not its function targets",
	},
	"go/compiler/lower/lowering_function_bind.go:checkBoundArguments:CallClosure.Closure": {
		"compiler",
		"asks the flow graph which values reach a bound function's target cell, which ClosureTargets answers Unknown, only to narrow the parameter-count stop below the type's every function; unknown reach falls back to that whole set (#04f5s0s)",
	},
	"go/compiler/lower/function_constructor.go:propertyClosureCall:CallClosure.Closure": {
		"compiler",
		"reads a call's property spelling and receiver through ir.MethodCallee for the allocator seal and the lexical initializer capture check; reach and targets still come from the flow graph and CallTargets",
	},
	"go/compiler/lower/lowering_collection_views.go:collectionViewCall:CallClosure.Closure": {
		"compiler",
		"reads a call's property spelling and receiver through ir.MethodCallee to find a member's call on a collection view parameter, which it rewrites into the direct Map or Set node (#8vcnjma); not its function targets",
	},
	"go/compiler/native/emitter_arguments_length.go:spreadArguments:Call.Function": {
		"runtime",
		"names the spread call signature",
	},
	"go/internal/flow/build.go:canThrow:ArraySort.Comparator": {
		"compiler",
		"MayThrow and library failure propagation, routed in step 2",
	},
	"go/compiler/lower/lowering_exceptions.go:libraryFailure:ArraySort.Comparator": {
		"compiler",
		"MayThrow and library failure propagation, routed in step 2",
	},
	"go/compiler/lower/lowering_exceptions.go:throwsOut:ArraySort.Comparator": {
		"compiler",
		"MayThrow and library failure propagation, routed in step 2",
	},
	"go/compiler/lower/class_static_guard_test.go:TestClassStaticInitializerCallIsEmitted:Call.Function": {
		"compiler",
		"names the function under test",
	},
	"go/compiler/lower/boxed_rest_spread_test.go:TestBoxedRestSpreadKeepsOneOperand:Call.Function": {
		"compiler",
		"names the function under test",
	},
	"go/compiler/lower/dispatch_lower_test.go:dispatchArms:CallClosure.Closure": {
		"compiler",
		"finds each dispatch arm's call by the table field it reads, the key it was lowered for, not its function targets (#d1chbm7)",
	},
	"go/compiler/lower/method_presence_test.go:TestMethodPresenceCallChecksItsOwnRead:CallClosure.Closure": {
		"compiler",
		"inspects the required and optional callee check's representation and located message, not its function targets",
	},
	"go/compiler/lower/lowering_view_widened.go:checkViewWidenedReads:Call.Function": {
		"compiler",
		"asks whether a direct call is lowering's own overload result check, whose call is a view entry (overloadCheckCalls), not its function targets",
	},
	"go/compiler/native/emitter_class_inheritance.go:callCode:Call.Function": {
		"runtime",
		"names the function to call",
	},
	"go/compiler/native/emitter_arrays.go:comparator:ArraySort.Comparator": {
		"runtime",
		"names the function to call",
	},
	"go/compiler/native/emitter.go:evaluate:Call.Function": {
		"runtime",
		"names the function to call",
	},
	"go/compiler/native/emitter.go:evaluate:CallClosure.Closure": {
		"runtime",
		"names the function to call",
	},
	"go/compiler/native/emitter_functions.go:arguments:Call.Function": {
		"runtime",
		"names the function to call",
	},
	"go/compiler/native/emitter_functions.go:callThrough:CallClosure.Closure": {
		"runtime",
		"names the function to call",
	},
	"go/compiler/native/emitter_functions.go:calledThrough:CallClosure.Closure": {
		"runtime",
		"names the function to call",
	},
	"go/compiler/native/loop_borrow_test.go:TestGlobalArgumentLending:Call.Function": {
		"runtime",
		"names the function under test",
	},
	"go/compiler/native/loop_borrow_test.go:TestLoopCallCoverage:Call.Function": {
		"runtime",
		"names the function under test",
	},
	"go/compiler/native/optional_value_call_test.go:optionalValueCallProgram:CallClosure.Closure": {
		"runtime",
		"rewrites the callee of the call it lowered into the optional call under test, not its function targets",
	},
}

func checkCallTargetReaders(test *testing.T, selected string) {
	test.Helper()
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	listingProduct := callTargetExports(test, selected)
	encoded, readError := os.ReadFile(filepath.Join(listingProduct, "listing.json"))
	if readError != nil {
		test.Fatal(readError)
	}
	var packages []build_cache.ListedPackage
	if decodeError := json.Unmarshal(encoded, &packages); decodeError != nil {
		test.Fatal(decodeError)
	}
	exports := map[string]string{}
	for index, listedPackage := range packages {
		if listedPackage.Export != "" {
			listedPackage.Export = filepath.Join(listingProduct, listedPackage.Export)
		}
		if listedPackage.Directory != "" {
			listedPackage.Directory = filepath.Join(root, listedPackage.Directory)
		}
		packages[index] = listedPackage
		exports[listedPackage.ImportPath] = listedPackage.Export
		// External tests may use declarations from export_test.go. Import their
		// package's test variant rather than the production-only export file.
		if path, _, variant := strings.Cut(
			listedPackage.ImportPath,
			" [",
		); variant && (path == listedPackage.ForTest || exports[path] == "") {
			exports[path] = listedPackage.Export
		}
	}
	fileSet := token.NewFileSet()
	imports := importer.ForCompiler(
		fileSet,
		"gc",
		func(path string) (io.ReadCloser, error) { return os.Open(exports[path]) },
	)
	irPackage, importError := imports.Import("github.com/system-inc/adamic/go/compiler/ir")
	if importError != nil {
		test.Fatal(importError)
	}
	protected := map[types.Object]string{}
	for _, field := range []string{"Call.Function", "CallClosure.Closure", "ArraySort.Comparator"} {
		parts := strings.Split(field, ".")
		structure, isStruct := irPackage.Scope().Lookup(parts[0]).Type().Underlying().(*types.Struct)
		if !isStruct {
			test.Fatalf("ir.%s is no longer a struct, so its %s field can't be protected", parts[0], parts[1])
		}
		for index := 0; index < structure.NumFields(); index++ {
			if structure.Field(index).Name() == parts[1] {
				protected[structure.Field(index)] = field
			}
		}
	}
	seen := map[string]bool{}
	for _, listedPackage := range packages {
		if strings.Contains(listedPackage.ImportPath, "[") ||
			listedPackage.ImportPath != "github.com/system-inc/adamic/"+selected {
			continue
		}
		for group, names := range [][]string{
			append(listedPackage.GoFiles, listedPackage.TestGoFiles...),
			listedPackage.XTestGoFiles,
		} {
			if len(names) == 0 {
				continue
			}
			packagePath := listedPackage.ImportPath
			if group == 1 {
				packagePath += "_test"
			}
			files := []*ast.File{}
			for _, name := range names {
				file, parseFileError := parser.ParseFile(fileSet, filepath.Join(listedPackage.Directory, name), nil, 0)
				if parseFileError != nil {
					test.Fatal(parseFileError)
				}
				files = append(files, file)
			}
			info := &types.Info{Selections: map[*ast.SelectorExpr]*types.Selection{}}
			configuration := types.Config{Importer: imports}
			if _, checkError := configuration.Check(packagePath, fileSet, files, info); checkError != nil {
				test.Fatal(checkError)
			}
			for _, file := range files {
				for _, declaration := range file.Decls {
					functionName := "<package>"
					if function, ok := declaration.(*ast.FuncDecl); ok {
						functionName = function.Name.Name
					}
					ast.Inspect(declaration, func(node ast.Node) bool {
						selector, ok := node.(*ast.SelectorExpr)
						if !ok {
							return true
						}
						selection := info.Selections[selector]
						if selection == nil || selection.Kind() != types.FieldVal {
							return true
						}
						field, guarded := protected[selection.Obj()]
						if !guarded {
							return true
						}
						// A bare assignment's left side writes the field; compound assignments and
						// address-taking can read it and intentionally remain guarded.
						writes := false
						ast.Inspect(declaration, func(node ast.Node) bool {
							assignment, ok := node.(*ast.AssignStmt)
							if ok && assignment.Tok == token.ASSIGN {
								for _, left := range assignment.Lhs {
									if left == selector {
										writes = true
									}
								}
							}
							return true
						})
						if writes {
							return true
						}
						path, relativePathError := filepath.Rel(root, fileSet.Position(selector.Pos()).Filename)
						if relativePathError != nil {
							test.Fatal(relativePathError)
						}
						key := filepath.ToSlash(path) + ":" + functionName + ":" + field
						seen[key] = true
						if _, allowed := targetReaders[key]; !allowed {
							test.Errorf(
								"unapproved call-target read %s at %s; use CallTargets or ClosureTargets",
								key,
								fileSet.Position(selector.Pos()),
							)
						}
						return true
					})
				}
			}
		}
	}
	for reader, entry := range targetReaders {
		if entry.owner != "compiler" && entry.owner != "runtime" || entry.reason == "" {
			test.Errorf("invalid reader metadata: %s", reader)
		}
		if strings.HasPrefix(reader, selected+"/") && !seen[reader] {
			test.Errorf("stale call-target allowlist entry %s; remove it", reader)
		}
	}
}

// callTargetExports is the export data of the packages TestCallTargetReaders reads, their tests included, and of what
// they import directly, a product built ahead so the test runs no go. go/importer opens only those: the rest of -deps
// (tsc's export data, most of it) is what a direct import's signature reaches, carried in its own export data
// (#mtvmz1w).
func callTargetExports(test *testing.T, selected string) string {
	test.Helper()
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work
	// Reads: go.work.sum
	// Reads: libraries/cohere
	return build_cache.GoDirectExports(test, "./"+selected, "./go/internal/leak_check")
}

// Not parallel: prepare this export group before parallel reader checks on four CPUs.
func TestCallTargetExportInputsNative(test *testing.T) {
	callTargetExports(test, "go/compiler/native")
}

// Not parallel: prepare this export group serially before parallel reader checks.
func TestCallTargetExportInputsLower(test *testing.T) {
	callTargetExports(test, "go/compiler/lower")
}

// Not parallel: prepare this export group serially before parallel reader checks.
func TestCallTargetExportInputsFresh(test *testing.T) {
	callTargetExports(test, "go/internal/fresh")
}

// Not parallel: prepare this export group serially before parallel reader checks.
func TestCallTargetExportInputsFlow(test *testing.T) {
	callTargetExports(test, "go/internal/flow")
}

func TestProduct_CallTargetReaderArchivesNative(test *testing.T) {
	test.Parallel()
	callTargetExports(test, "go/compiler/native")
}

func TestProduct_CallTargetReaderArchivesLower(test *testing.T) {
	test.Parallel()
	callTargetExports(test, "go/compiler/lower")
}

func TestProduct_CallTargetReaderArchivesFresh(test *testing.T) {
	test.Parallel()
	callTargetExports(test, "go/internal/fresh")
}

func TestProduct_CallTargetReaderArchivesFlow(test *testing.T) {
	test.Parallel()
	callTargetExports(test, "go/internal/flow")
}

func TestCallTargetReadersNative(test *testing.T) {
	test.Parallel()
	checkCallTargetReaders(test, "go/compiler/native")
}

// Ruling: Adamic.md#functions.bind-parameter-count.
func TestCallTargetReadersLower(test *testing.T) {
	test.Parallel()
	checkCallTargetReaders(test, "go/compiler/lower")
}

func TestCallTargetReadersFresh(test *testing.T) {
	test.Parallel()
	checkCallTargetReaders(test, "go/internal/fresh")
}

func TestCallTargetReadersFlow(test *testing.T) {
	test.Parallel()
	checkCallTargetReaders(test, "go/internal/flow")
}
