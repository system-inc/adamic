package runtime_products

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A stoppingRecorder is a testing.TB whose Fatal, Fatalf and Skipf record what they're given and stop the caller there,
// as the testing package's do, so a test can read what a helper of this package failed with.
type stoppingRecorder struct {
	testing.TB
	failed string
}

// stopped is what a stoppingRecorder panics with to stop its caller, which recover takes back.
type stopped struct{}

func (recorder *stoppingRecorder) Helper() {
	// A recorder keeps only the message it's given, with no frames of its own to leave out of it.
}

func (recorder *stoppingRecorder) Fatal(arguments ...any) {
	recorder.failed = fmt.Sprint(arguments...)
	panic(stopped{})
}

func (recorder *stoppingRecorder) Fatalf(format string, arguments ...any) {
	recorder.failed = fmt.Sprintf(format, arguments...)
	panic(stopped{})
}

func (recorder *stoppingRecorder) Skipf(format string, arguments ...any) {
	recorder.failed = "skipped: " + fmt.Sprintf(format, arguments...)
	panic(stopped{})
}

// recover, deferred, takes back a stoppingRecorder's stop and lets any other panic go on.
func (recorder *stoppingRecorder) recover() {
	if recovered := recover(); recovered != nil {
		if _, ok := recovered.(stopped); !ok {
			panic(recovered)
		}
	}
}

// go/tests/oracle makes no runtime archive of its own: none of its files, its test files with them, builds a
// native_runtime.RuntimeRequest, so every archive its tests link is built here, lean, keyed by runtime_products' import
// closure (build_cache's leanRecipeOf), which holds no file of go/tests/oracle (build_cache's
// TestALeanRecipeIsTheCodeThatMakesTheBuild), and an edit of an oracle test leaves every archive's key alone. Its
// program region's archives were built there with build_cache.Product, keyed by oracle's whole test binary, so an edit
// of any oracle test rebuilt all 54; they're asked of ProgramArchive now, by the product shards and the builds that
// link them alike. The scan itself is held on a file of its own holding that old build. Mutant: oracle's program region
// archives built with build_cache.Product again.
func TestOracleMakesNoArchiveOfItsOwn(test *testing.T) {
	test.Parallel()
	// This lists the whole folder, so a file added or removed there moves the key.
	// Reads paths: go/tests/oracle/*
	findings, asked, archivesMadeInError := archivesMadeIn(
		filepath.Join(repositoryRoot(test), "go", "tests", "oracle"),
		"ProgramArchive",
	)
	if archivesMadeInError != nil {
		test.Fatal(archivesMadeInError)
	}
	if len(findings) > 0 {
		test.Errorf(
			"go/tests/oracle builds a runtime archive of its own, keyed by its test binary rather than runtime_products' lean recipe:\n%s",
			strings.Join(findings, "\n"),
		)
	}
	if asked == 0 {
		test.Error(
			"no file of go/tests/oracle asks ProgramArchive for a program region's archive, so the scan read nothing it should",
		)
	}
	fixture := test.TempDir()
	old := "package oracle\n\nimport (\n\t\"testing\"\n\n\t\"github.com/system-inc/adamic/go/compiler/build_cache\"\n" +
		"\t\"github.com/system-inc/adamic/go/compiler/compiler_job_server\"\n" +
		"\t\"github.com/system-inc/adamic/go/compiler/native/runtime_products\"\n" +
		"\t\"github.com/system-inc/adamic/go/compiler/native_runtime\"\n)\n\n" +
		"func programRegionRuntime(t *testing.T, options native_runtime.Options, features []string) string {\n" +
		"\trequest, err := native_runtime.RuntimeRequestFor(options, features...)\n\tif err != nil {\n" +
		"\t\tt.Fatal(err)\n\t}\n\tjobserver, err := compiler_job_server.Process()\n" +
		"\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n" +
		"\treturn build_cache.Product(t, runtime_products.Inputs(request), func(directory string) error { return request.Build(directory, 1, jobserver) })\n}\n"
	if writeError := os.WriteFile(
		filepath.Join(fixture, "program_region_products_test.go"),
		[]byte(old),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	if found, _, archivesMadeInError := archivesMadeIn(
		fixture,
		"ProgramArchive",
	); archivesMadeInError != nil || len(found) != 1 {
		test.Errorf(
			"the scan of oracle's old program region build found %q (%v), want its one request.Build",
			found,
			archivesMadeInError,
		)
	}
}

// go/command/adamic makes no runtime archive of its own, as go/tests/oracle makes none
// (TestOracleMakesNoArchiveOfItsOwn): the one only it reads, its debug build's, is asked of CommandArchive and built
// here, lean, and each it shares is found by build_cache.BuiltElsewhere, built by its owner. Its debug archive was
// built there with build_cache.Product, keyed by go/command/adamic's whole test binary, the compiler with it, so nearly
// every compiler change rebuilt it. The scan itself is held on a file of its own holding that old build. Mutant:
// go/command/adamic's debug archive built with build_cache.Product again.
func TestCommandMakesNoArchiveOfItsOwn(test *testing.T) {
	test.Parallel()
	// This lists the whole folder, so a file added or removed there moves the key.
	// Reads paths: go/command/adamic/*
	findings, asked, archivesMadeInError := archivesMadeIn(
		filepath.Join(repositoryRoot(test), "go", "command", "adamic"),
		"CommandArchive",
	)
	if archivesMadeInError != nil {
		test.Fatal(archivesMadeInError)
	}
	if len(findings) > 0 {
		test.Errorf(
			"go/command/adamic builds a runtime archive of its own, keyed by its test binary rather than runtime_products' lean recipe:\n%s",
			strings.Join(findings, "\n"),
		)
	}
	if asked == 0 {
		test.Error(
			"no file of go/command/adamic asks CommandArchive for its debug build's archive, so the scan read nothing it should",
		)
	}
	fixture := test.TempDir()
	old := "package main\n\nimport (\n\t\"testing\"\n\n\t\"github.com/system-inc/adamic/go/compiler/build_cache\"\n" +
		"\t\"github.com/system-inc/adamic/go/compiler/compiler_job_server\"\n" +
		"\t\"github.com/system-inc/adamic/go/compiler/native/runtime_products\"\n" +
		"\t\"github.com/system-inc/adamic/go/compiler/native_runtime\"\n)\n\n" +
		"func commandRuntimeProduct(t *testing.T, options native_runtime.Options, owner string) {\n" +
		"\trequest, err := native_runtime.RuntimeRequestFor(options)\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n" +
		"\tjobserver, err := compiler_job_server.Process()\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n" +
		"\tbuild := func(directory string) error { return request.Build(directory, 4, jobserver) }\n\tif owner != \"\" {\n\t\tbuildcache.BuiltElsewhere(t, \"the archive\", runtime_products.Inputs(request), owner, build)\n\t} else {\n\t\tbuildcache.Product(t, runtime_products.Inputs(request), build)\n\t}\n}\n"
	if writeError := os.WriteFile(filepath.Join(fixture, "runtimes_test.go"), []byte(old), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if found, _, archivesMadeInError := archivesMadeIn(
		fixture,
		"CommandArchive",
	); archivesMadeInError != nil || len(found) != 1 {
		test.Errorf(
			"the scan of go/command/adamic's old debug archive build found %q (%v), want its one request.Build",
			found,
			archivesMadeInError,
		)
	}
}

// archivesMadeIn is each place a Go file of directory, test files with them, builds a runtime archive: Build named on a
// request a function there holds, a value of native_runtime.RuntimeRequestFor or a parameter or variable of
// native_runtime.RuntimeRequest's type, and how many calls there ask runtime_products' function named asking
// (ProgramArchive or CommandArchive) for one. A Build in a function literal handed straight to
// build_cache.BuiltElsewhere finds an archive and makes none: under the trace that build never runs, and the archive is
// its owner's, as runtime_products' Find finds it.
func archivesMadeIn(directory, asking string) (findings []string, asked int, archivesMadeInError error) {
	entries, readDirectoryError := os.ReadDir(directory)
	if readDirectoryError != nil {
		return nil, 0, readDirectoryError
	}
	fileSet := token.NewFileSet()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		file, parseFileError := parser.ParseFile(
			fileSet,
			filepath.Join(directory, entry.Name()),
			nil,
			parser.SkipObjectResolution,
		)
		if parseFileError != nil {
			return nil, 0, parseFileError
		}
		nativeName, productsName, buildcacheName := "", "", ""
		for _, imported := range file.Imports {
			path, unquoteError := strconv.Unquote(imported.Path.Value)
			if unquoteError != nil {
				return nil, 0, fmt.Errorf("%s: an import path that isn't a string: %w", entry.Name(), unquoteError)
			}
			name := ""
			if imported.Name != nil {
				name = imported.Name.Name
			}
			switch path {
			case modulePath + "/go/compiler/native_runtime":
				nativeName = cmp.Or(name, "native_runtime")
			case modulePath + "/go/compiler/native/runtime_products":
				productsName = cmp.Or(name, "runtime_products")
			case modulePath + "/go/compiler/build_cache":
				buildcacheName = cmp.Or(name, "build_cache")
			}
		}
		qualified := func(expression ast.Expr, packagePath, name string) bool {
			selector, ok := ast.Unparen(expression).(*ast.SelectorExpr)
			if !ok || packagePath == "" {
				return false
			}
			qualifier, ok := selector.X.(*ast.Ident)
			return ok && qualifier.Name == packagePath && selector.Sel.Name == name
		}
		isRequest := func(expression ast.Expr) bool {
			// named is the type expression with a pointer's star taken off.
			named := expression
			if star, ok := expression.(*ast.StarExpr); ok {
				named = star.X
			}
			return qualified(named, nativeName, "RuntimeRequest")
		}
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil {
				continue
			}
			requests := map[string]bool{}
			ast.Inspect(function, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.Field:
					if isRequest(node.Type) {
						for _, name := range node.Names {
							requests[name.Name] = true
						}
					}
				case *ast.ValueSpec:
					made := node.Type != nil && isRequest(node.Type)
					for _, value := range node.Values {
						if call, ok := value.(*ast.CallExpr); ok &&
							qualified(call.Fun, nativeName, "RuntimeRequestFor") {
							made = true
						}
					}
					for _, name := range node.Names {
						requests[name.Name] = requests[name.Name] || made
					}
				case *ast.AssignStmt:
					if len(node.Rhs) == 1 && len(node.Lhs) > 0 {
						if call, ok := node.Rhs[0].(*ast.CallExpr); ok &&
							qualified(call.Fun, nativeName, "RuntimeRequestFor") {
							if name, ok := node.Lhs[0].(*ast.Ident); ok {
								requests[name.Name] = true
							}
						}
					}
				}
				return true
			})
			finds := map[*ast.FuncLit]bool{}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.FuncLit:
					return !finds[node]
				case *ast.SelectorExpr:
					if name, ok := node.X.(*ast.Ident); ok && requests[name.Name] && node.Sel.Name == "Build" {
						position := fileSet.Position(node.Pos())
						findings = append(findings, fmt.Sprintf(
							"%s:%d: %s.Build in %s",
							filepath.Base(position.Filename),
							position.Line,
							name.Name,
							function.Name.Name,
						))
					}
				case *ast.CallExpr:
					if qualified(node.Fun, productsName, asking) {
						asked++
					}
					if qualified(node.Fun, buildcacheName, "BuiltElsewhere") {
						for _, argument := range node.Args {
							if literal, ok := argument.(*ast.FuncLit); ok {
								finds[literal] = true
							}
						}
					}
				}
				return true
			})
		}
	}
	return findings, asked, nil
}
