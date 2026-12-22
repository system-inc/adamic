package build_cache

import (
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// leanRun settles one traced run of a build of port, lean or not, in a rig of its own: before is a file its test reads
// before the build (a shard's own case), and the build reads source/a.c in its window, and notes.txt in a process it
// starts. It returns the run's report for port and the set's entries.
func leanRun(test *testing.T, lean bool, before string) (Report, []string) {
	test.Helper()
	rig := newRig(test)
	if lean {
		LeanProduct(test, port, building("built"))
	} else {
		Product(test, port, building("built"))
	}
	build := rig.built(test)["port"]
	child := rig.pid + 1
	rig.open(rig.pid, before)
	rig.window(build.Build, func() {
		rig.open(rig.pid, "source/a.c")
		rig.add(rig.pid, `clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD) = %d`, child)
		rig.open(child, "notes.txt")
		rig.add(child, "+++ exited with 0 +++")
	})
	settlement := rig.settle(test)
	if len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	for _, report := range settlement.Reports {
		if report.Outcome == ReportSettled {
			return report, rig.entries(test, build.NameKey)
		}
	}
	test.Fatalf("no settled report: %+v", settlement.Reports)
	return Report{}, nil
}

// A lean build's read set is its own (#mmpt615, Node's ruling): what its process and the processes it starts read in
// its window, and every file its declared Files name, read or not, never what its test read before it. So two tests
// that read different cases before asking for one lean product settle it under one key, where a build that isn't lean
// keeps the superset, its test's earlier reads included, and settles two. The report names how each was taken.
// Mutants that each fail it: lean ignored; the declared files left out; the window's subprocesses dropped.
// Not parallel: newRig.
func TestALeanBuildIsKeyedByItsWindowAndItsDeclaredFilesAlone(test *testing.T) {
	first, entries := leanRun(test, true, "go.sum")
	if first.Window != BuildWindowed {
		test.Fatalf("a lean build's reads were taken as %q", first.Window)
	}
	for _, want := range []string{
		"content source/a.c",
		"content source/b.c",
		"listing source",
		"content include/x.h",
		"content notes.txt",
	} {
		if !slices.Contains(entries, want) {
			test.Errorf("the lean set lacks %q: %q", want, entries)
		}
	}
	if slices.Contains(entries, "content go.sum") {
		test.Errorf("the lean set holds what its test read before it: %q", entries)
	}
	if second, _ := leanRun(test, true, "include/x.h"); second.Key != first.Key {
		test.Errorf(
			"two tests reading different files before one lean build settled it under %s and %s",
			first.Key[:12],
			second.Key[:12],
		)
	}
	one, oneEntries := leanRun(test, false, "go.sum")
	two, _ := leanRun(test, false, "notes.txt")
	if one.Window != BuildSuperset || !slices.Contains(oneEntries, "content go.sum") || one.Key == two.Key {
		test.Errorf(
			"a build that isn't lean: taken as %q, holds go.sum %v, keys %s and %s; want the superset, its test's reads in it, two keys",
			one.Window,
			slices.Contains(oneEntries, "content go.sum"),
			one.Key[:12],
			two.Key[:12],
		)
	}
}

// Only the packages build_cache reviewed build lean (leanCallers): a lean build is keyed without what its caller read
// before it, so a caller that handed it bytes of its own would key it without them. A caller is any file that imports
// build_cache, under any name, a dot import too, and calls LeanProduct or LeanGet, build_cache's own subpackages
// included (Mentat's S3: a text match let an aliased import through). build_cache's own files are the reviewer, never a
// caller, and cohere is a module of its own, which can't import adamic's internal packages. Mutants: a caller added to
// the tree and not to leanCallers; one importing build_cache under another name.
func TestOnlyReviewedPackagesBuildLean(test *testing.T) {
	test.Parallel()
	root := repositoryRootForTest(test)
	callers := leanCallersIn(test, root)
	for _, caller := range callers {
		if !slices.ContainsFunc(
			leanCallers,
			func(reviewed leanCaller) bool { return reviewed.packageDirectory == caller },
		) {
			test.Errorf("%s builds lean, and isn't one of build_cache's reviewed lean callers %v", caller, leanCallers)
		}
	}
	if !slices.Contains(callers, "go/compiler/native/runtime_products") {
		test.Fatalf("lean callers found: %v; want runtime_products among them", callers)
	}
	aliased := test.TempDir()
	write(
		test,
		aliased,
		"caller/aliased.go",
		"package caller\n\nimport cache \"github.com/system-inc/adamic/go/compiler/build_cache\"\n\nvar _, _ = cache.LeanGet(cache.Inputs{}, nil)\n",
	)
	write(
		test,
		aliased,
		"dotted/dotted.go",
		"package dotted\n\nimport . \"github.com/system-inc/adamic/go/compiler/build_cache\"\n\nvar _, _ = LeanGet(Inputs{}, nil)\n",
	)
	write(
		test,
		aliased,
		"plain/plain.go",
		"package plain\n\nimport \"github.com/system-inc/adamic/go/compiler/build_cache\"\n\nvar _, _ = build_cache.Get(build_cache.Inputs{}, nil)\n",
	)
	if found := leanCallersIn(test, aliased); !slices.Equal(found, []string{"caller", "dotted"}) {
		test.Errorf("lean callers by an alias and a dot import: %v; want caller and dotted", found)
	}
	if findings := handedBuildsIn(test, root); len(findings) != 0 {
		test.Errorf("a LeanProductOf build isn't a top-level function of its package, named: %q", findings)
	}
}

// A LeanProductOf build is a top-level function of its package, by name, never a function literal, a variable or a
// method value (#zb9268t, Node's ruling): so it takes nothing from its caller but what it's handed, and lean_census'
// package-variable rule covers what it reads. The rule is the argument's syntax alone. Mutants that each fail it: a
// literal let through; a package variable holding a function let through; a top-level function refused.
func TestALeanProductOfBuildIsATopLevelFunctionByName(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	const header = "package %s\n\nimport \"github.com/system-inc/adamic/go/compiler/build_cache\"\n\n"
	for name, body := range map[string]string{
		"named":    "func build(build_cache.Handed, string) error { return nil }\n\nvar _ = build_cache.LeanProductOf(nil, build_cache.Handed{}, build)\n",
		"literal":  "var _ = build_cache.LeanProductOf(nil, build_cache.Handed{}, func(build_cache.Handed, string) error { return nil })\n",
		"variable": "var build = func(build_cache.Handed, string) error { return nil }\n\nvar _ = build_cache.LeanProductOf(nil, build_cache.Handed{}, build)\n",
		"method":   "type maker struct{}\n\nfunc (maker) build(build_cache.Handed, string) error { return nil }\n\nvar _ = build_cache.LeanProductOf(nil, build_cache.Handed{}, maker{}.build)\n",
	} {
		write(test, root, name+"/"+name+".go", fmt.Sprintf(header, name)+body)
	}
	findings := strings.Join(handedBuildsIn(test, root), "\n")
	for _, refused := range []string{"literal", "variable", "method"} {
		if !strings.Contains(findings, refused+"/"+refused+".go") {
			test.Errorf("a %s build wasn't refused: %q", refused, findings)
		}
	}
	if strings.Contains(findings, "named/") {
		test.Errorf("a top-level function by name was refused: %q", findings)
	}
}

// handedBuildsIn is each call of build_cache's LeanProductOf under root whose build argument isn't an identifier naming
// a top-level function, with no receiver, declared in the same package, as "<file>:<line>: <why>".
func handedBuildsIn(test *testing.T, root string) []string {
	test.Helper()
	const importPath = "github.com/system-inc/adamic/go/compiler/build_cache"
	type parsed struct {
		name string
		file *ast.File
		set  *token.FileSet
	}
	packages := map[string][]parsed{}
	// The walk lists every folder, so a file added or removed anywhere moves the key.
	// Reads paths: *
	walkError := filepath.WalkDir(root, func(name string, entry os.DirEntry, pathError error) error {
		if pathError != nil {
			return nil
		}
		if entry.IsDir() &&
			(entry.Name() == ".git" || entry.Name() == "node_modules" ||
				name == filepath.Join(root, "libraries", "cohere")) {
			return filepath.SkipDir
		}
		if entry.IsDir() || !strings.HasSuffix(name, ".go") {
			return nil
		}
		content, readError := os.ReadFile(name)
		if readError != nil ||
			!strings.Contains(string(content), "LeanProductOf") && !strings.Contains(string(content), importPath) {
			return nil
		}
		set := token.NewFileSet()
		file, parseFileError := parser.ParseFile(set, name, content, parser.SkipObjectResolution)
		if parseFileError != nil {
			return nil
		}
		packages[filepath.Dir(name)] = append(packages[filepath.Dir(name)], parsed{name, file, set})
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	var findings []string
	for _, files := range packages {
		functions := map[string]bool{}
		for _, each := range files {
			for _, declaration := range each.file.Decls {
				if function, ok := declaration.(*ast.FuncDecl); ok && function.Recv == nil {
					functions[function.Name.Name] = true
				}
			}
		}
		for _, each := range files {
			relative, relativePathError := filepath.Rel(root, each.name)
			if relativePathError != nil {
				test.Fatal(relativePathError)
			}
			ast.Inspect(each.file, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				called := ""
				switch function := call.Fun.(type) {
				case *ast.SelectorExpr:
					called = function.Sel.Name
				case *ast.Ident:
					called = function.Name
				}
				if called != "LeanProductOf" || len(call.Args) != 3 {
					return true
				}
				at := each.set.Position(call.Pos()).Line
				if build, ok := call.Args[2].(*ast.Ident); !ok || !functions[build.Name] {
					findings = append(findings, fmt.Sprintf(
						"%s:%d: its build isn't a top-level function of the package, by name",
						relative,
						at,
					))
				}
				return true
			})
		}
	}
	slices.Sort(findings)
	return findings
}

// leanCallersIn is every package under root, by its directory relative to root, a file of which calls build_cache's
// LeanProduct or LeanGet.
func leanCallersIn(test *testing.T, root string) []string {
	test.Helper()
	const importPath = "github.com/system-inc/adamic/go/compiler/build_cache"
	found := map[string]bool{}
	// The walk lists every folder, so a file added or removed anywhere moves the key.
	// Reads paths: *
	walkError := filepath.WalkDir(root, func(name string, entry os.DirEntry, pathError error) error {
		if pathError != nil {
			return nil
		}
		if entry.IsDir() &&
			(entry.Name() == ".git" || entry.Name() == "node_modules" ||
				name == filepath.Join(root, "libraries", "cohere")) {
			return filepath.SkipDir
		}
		if entry.IsDir() ||
			!strings.HasSuffix(name, ".go") ||
			filepath.Dir(name) == filepath.Join(root, "go", "compiler", "build_cache") {
			return nil
		}
		content, readError := os.ReadFile(name)
		if readError != nil || !strings.Contains(string(content), importPath) {
			return nil
		}
		file, parseFileError := parser.ParseFile(token.NewFileSet(), name, content, parser.SkipObjectResolution)
		if parseFileError != nil {
			test.Errorf("%s: %v", name, parseFileError)
			return nil
		}
		local := ""
		for _, imported := range file.Imports {
			if strings.Trim(imported.Path.Value, "`\"") != importPath {
				continue
			}
			local = "build_cache"
			if imported.Name != nil {
				local = imported.Name.Name
			}
		}
		lean := func(called string) bool {
			return called == "LeanProduct" || called == "LeanGet" || called == "LeanProductOf"
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.SelectorExpr:
				if receiver, ok := node.X.(*ast.Ident); ok &&
					local != "" &&
					local != "." &&
					receiver.Name == local &&
					lean(node.Sel.Name) {
					found[filepath.Dir(name)] = true
				}
			case *ast.Ident:
				if local == "." && lean(node.Name) {
					found[filepath.Dir(name)] = true
				}
			}
			return true
		})
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	var callers []string
	for directory := range found {
		relative, relativePathError := filepath.Rel(root, directory)
		if relativePathError != nil {
			test.Fatal(relativePathError)
		}
		callers = append(callers, filepath.ToSlash(relative))
	}
	sort.Strings(callers)
	return callers
}

// leanSettle settles one lean build of inputs in a rig of its own, with trace writing the run around the build's id. It
// returns the settlement, the settled report (empty when none settled) and the settled set's entries.
func leanSettle(test *testing.T, inputs Inputs, trace func(rig *rig, id string)) (Settlement, Report, []string) {
	test.Helper()
	rig := newRig(test)
	product(test, inputs, building("built"), &leanBuild{})
	build := rig.built(test)[inputs.Name]
	trace(rig, build.Build)
	settlement := rig.settle(test)
	for _, report := range settlement.Reports {
		if report.Outcome == ReportSettled {
			return settlement, report, rig.entries(test, build.NameKey)
		}
	}
	return settlement, Report{}, nil
}

// A file a lean build's test wrote before its window is never the build's own output (Mentat's M1): the reads behind
// those bytes are the test's, outside the window, so the file reads by content, and a temporary file no key can name
// refuses the build. One the build's processes wrote in its window is theirs, whatever was written there before.
// Mutants that each fail it: the window's writes counted since the run began; a writer kept once a process for the
// whole run.
// Not parallel: newRig.
func TestAWriteBeforeALeanBuildsWindowIsAnInputOfIt(test *testing.T) {
	const generated = "/tmp/adamic-written-before-the-window/gen.h"
	before := func(rig *rig, id string) {
		rig.open(rig.pid, "notes.txt")
		rig.write(rig.pid, generated)
		rig.window(id, func() {
			rig.open(rig.pid, "source/a.c")
			rig.open(rig.pid, generated)
		})
	}
	if settlement, _, _ := leanSettle(
		test,
		port,
		before,
	); len(settlement.Refused) != 1 || !strings.Contains(settlement.Refused[0], "temp not made by this run") {
		test.Errorf(
			"a lean build reading what its test wrote before its window: settled %q, refused %q; want it refused as temp not made by this run",
			settlement.Settled,
			settlement.Refused,
		)
	}
	for name, trace := range map[string]func(rig *rig, id string){
		"written in the window": func(rig *rig, id string) {
			rig.window(id, func() {
				rig.write(rig.pid, generated)
				rig.open(rig.pid, generated)
			})
		},
		"written before and again in the window": func(rig *rig, id string) {
			rig.write(rig.pid, generated)
			rig.window(id, func() {
				rig.write(rig.pid, generated)
				rig.open(rig.pid, generated)
			})
		},
	} {
		if settlement, report, _ := leanSettle(test, port, trace); report.Window != BuildWindowed {
			test.Errorf(
				"%s: settled %q, refused %q; want it the build's own output, settled windowed",
				name,
				settlement.Settled,
				settlement.Refused,
			)
		}
	}
}

// A build-begin from a thread the trace hasn't placed yet opens its window at the marker, for the process the build's
// id names, so what that process's placed threads read before the thread is placed is the build's (Mentat's M2). A
// marker whose id names a process the trace doesn't know yet opens the window once its thread is placed, late, and a
// lean build whose window opened late keys by its superset, as its report says (S1). One opened for the id's process
// whose thread the trace then placed in another process is lost. Mutants that each fail it: no opening at the marker; a
// late window read as placed; the marker's process never checked against the opening's.
// Not parallel: newRig.
func TestALeanBuildsWindowOpensAtItsMarker(test *testing.T) {
	thread := func(rig *rig) int { return rig.pid + 7 }
	settlement, report, entries := leanSettle(test, port, func(rig *rig, id string) {
		rig.open(rig.pid, "go.sum")
		rig.marker(thread(rig), "build-begin", id)
		rig.open(rig.pid, "notes.txt")
		rig.add(rig.pid, `clone(child_stack=0x7f, flags=CLONE_VM|CLONE_THREAD) = %d`, thread(rig))
		rig.open(thread(rig), "source/a.c")
		rig.marker(thread(rig), "build-end", id)
	})
	if report.Window != BuildWindowed ||
		!slices.Contains(entries, "content notes.txt") ||
		slices.Contains(entries, "content go.sum") {
		test.Errorf(
			"a marker on a thread placed after it: settled %q, refused %q, taken as %q, entries %q; want it windowed, holding notes.txt read before its thread was placed, never go.sum",
			settlement.Settled,
			settlement.Refused,
			report.Window,
			entries,
		)
	}
	settlement, report, entries = leanSettle(test, port, func(rig *rig, id string) {
		command := rig.pid + 100
		rig.open(command, "go.sum")
		rig.marker(rig.pid, "build-begin", id)
		rig.add(command, `clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD) = %d`, rig.pid)
		rig.open(rig.pid, "source/a.c")
		rig.marker(rig.pid, "build-end", id)
	})
	if report.Window != BuildLeanSuperset || !slices.Contains(entries, "content source/a.c") {
		test.Errorf(
			"a marker of a process the trace placed after it: settled %q, refused %q, taken as %q, entries %q; want the lean superset",
			settlement.Settled,
			settlement.Refused,
			report.Window,
			entries,
		)
	}
	other := func(rig *rig) int { return rig.pid + 50 }
	settlement, report, _ = leanSettle(test, port, func(rig *rig, id string) {
		rig.open(rig.pid, "go.sum")
		rig.add(rig.pid, `clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD) = %d`, other(rig))
		rig.marker(thread(rig), "build-begin", id)
		rig.add(other(rig), `clone(child_stack=0x7f, flags=CLONE_VM|CLONE_THREAD) = %d`, thread(rig))
		rig.open(thread(rig), "source/a.c")
		rig.marker(thread(rig), "build-end", id)
	})
	if report.Window != BuildLeanSuperset {
		test.Errorf(
			"a window opened for the id's process, its thread placed in another while it's open: settled %q, refused %q, taken as %q; want the lean superset",
			settlement.Settled,
			settlement.Refused,
			report.Window,
		)
	}
	settlement, _, _ = leanSettle(test, port, func(rig *rig, id string) {
		rig.open(rig.pid, "go.sum")
		rig.add(rig.pid, `clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD) = %d`, other(rig))
		rig.marker(thread(rig), "build-begin", id)
		rig.marker(rig.pid, "build-end", id)
		rig.add(other(rig), `clone(child_stack=0x7f, flags=CLONE_VM|CLONE_THREAD) = %d`, thread(rig))
	})
	if len(settlement.Refused) != 1 ||
		!strings.Contains(settlement.Refused[0], "the trace placed its marker in another") {
		test.Errorf(
			"a window opened for the id's process, ended, its thread then placed in another: settled %q, refused %q; want it lost",
			settlement.Settled,
			settlement.Refused,
		)
	}
}

// A lean build's declared path it can't read whole refuses it, named, never dropped (Mentat's S2, Node's must): the
// build may have taken its bytes before its window, and the key would lack them. A file or a directory the tree doesn't
// carry, and a directory that can't be read, each refuse; a declared path that isn't there reads as absent and settles.
// Mutants that each fail it: an untracked file dropped; an untracked directory skipped; a walk's error ignored; the
// declared directory's own error read as absent.
// Not parallel: newRig.
func TestALeanBuildsDeclaredPathItCantReadWholeRefusesIt(test *testing.T) {
	if os.Geteuid() == 0 {
		test.Skip("root reads a directory whatever its mode")
	}
	seal := func(test *testing.T, directory string) {
		if changeModeError := os.Chmod(directory, 0); changeModeError != nil {
			test.Fatal(changeModeError)
		}
		test.Cleanup(func() {
			if changeModeError := os.Chmod(directory, 0o755); changeModeError != nil {
				test.Error(changeModeError)
			}
		})
	}
	withFiles := func(files ...string) Inputs {
		inputs := port
		inputs.Files = files
		return inputs
	}
	for name, testCase := range map[string]struct {
		inputs  Inputs
		make    func(test *testing.T, rig *rig)
		refusal string
	}{
		"an untracked declared file": {
			withFiles("source", "stray.h"),
			func(test *testing.T, rig *rig) { write(test, rig.root, "stray.h", "#define S 1\n") },
			"stray.h is a file the tree doesn't carry",
		},
		"an untracked file in a declared directory": {
			port,
			func(test *testing.T, rig *rig) { write(test, rig.root, "source/extra.c", "int e;\n") },
			"extra.c is a file the tree doesn't carry",
		},
		"an untracked directory in a declared directory": {
			port,
			func(test *testing.T, rig *rig) { write(test, rig.root, "source/generated/g.c", "int g;\n") },
			"generated is a directory the tree doesn't carry",
		},
		"a declared directory it can't read": {
			port,
			func(test *testing.T, rig *rig) { seal(test, filepath.Join(rig.root, "include")) },
			"declared include can't be read whole",
		},
		"a directory it can't read in a declared directory": {port, func(test *testing.T, rig *rig) {
			write(test, rig.root, "source/deep/d.c", "int d;\n")
			gitIn(test, rig.root, "add", ".")
			gitIn(test, rig.root, "commit", "-q", "-m", "deep")
			forgetTracked()
			seal(test, filepath.Join(rig.root, "source", "deep"))
		}, "declared source can't be read whole"},
		"a declared file that isn't there": {withFiles("source", "gone.h"), nil, ""},
	} {
		settlement, report, entries := leanSettle(test, testCase.inputs, func(rig *rig, id string) {
			if testCase.make != nil {
				testCase.make(test, rig)
			}
			rig.window(id, func() { rig.open(rig.pid, "source/a.c") })
		})
		switch {
		case testCase.refusal == "" && (report.Window != BuildWindowed || !slices.Contains(entries, "exists gone.h")):
			test.Errorf(
				"%s: settled %q, refused %q, entries %q; want it settled, the path read as absent",
				name,
				settlement.Settled,
				settlement.Refused,
				entries,
			)
		case testCase.refusal != "" &&
			(len(settlement.Refused) != 1 || !strings.Contains(settlement.Refused[0], testCase.refusal)):
			test.Errorf(
				"%s: settled %q, refused %q; want it refused naming %q",
				name,
				settlement.Settled,
				settlement.Refused,
				testCase.refusal,
			)
		}
	}
}

// A windowed lean build of build_cache's own, or of a lean caller naming its census (runtime_products, #gr5y0yf
// item 1), is keyed by the code that makes it (leanRecipeFor, #earlycut, Node's approved design), never by the recipe
// of the binary that settled it. A build that isn't lean, a lean build whose window opened late, and the windowed build
// of a lean caller naming no census (agreement_products) keep the binary's whole recipe: a caller's code is keyed lean
// only once its census holds, failing closed (Node's reading 1). Two lean builds one process settles, build_cache's own
// and runtime_products', are each keyed by its own caller's recipe. Mutants that each fail it: a windowed lean build
// given the whole recipe; a late window given the lean recipe; a caller naming no census given the lean recipe; a
// caller naming one given the whole recipe; the lean recipes held by the binary alone, not the caller; Report.Lean set
// for the whole recipe.
// Not parallel: newRig, and it replaces recipeFor and leanRecipeFor.
func TestALeanBuildIsKeyedByTheCodeThatMakesIt(test *testing.T) {
	runtimeCaller, agreementCaller := modulePath+
		"/go/compiler/native/runtime_products", modulePath+"/go/compiler/native/agreement_products"
	// Each recipe by a file of its own: the whole recipe go.mod, build_cache's lean recipe notes.txt, a caller's
	// go.sum.
	stub := func(asked *[]string) {
		recipeFor = func(string, journalEntry) recipe {
			*asked = append(*asked, "whole")
			return recipe{entries: []readEntry{{Kind: "content", Path: "go.mod"}}}
		}
		leanRecipeFor = func(_, called string, _ journalEntry) recipe {
			*asked = append(*asked, "lean "+called)
			if called == "" {
				return recipe{entries: []readEntry{{Kind: "content", Path: "notes.txt"}}}
			}
			return recipe{entries: []readEntry{{Kind: "content", Path: "go.sum"}}}
		}
	}
	run := func(lean *leanBuild, late bool) (Report, []string, []string) {
		test.Helper()
		rig := newRig(test)
		var asked []string
		stub(&asked)
		product(test, port, building("built"), lean)
		build := rig.built(test)["port"]
		if late {
			command := rig.pid + 100
			rig.open(command, "go.sum")
			rig.marker(rig.pid, "build-begin", build.Build)
			rig.add(command, `clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD) = %d`, rig.pid)
			rig.open(rig.pid, "source/a.c")
			rig.marker(rig.pid, "build-end", build.Build)
		} else {
			rig.window(build.Build, func() { rig.open(rig.pid, "source/a.c") })
		}
		settlement := rig.settle(test)
		for _, report := range settlement.Reports {
			if report.Outcome == ReportSettled {
				return report, rig.entries(test, build.NameKey), asked
			}
		}
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
		return Report{}, nil, nil
	}
	report, entries, asked := run(&leanBuild{}, false)
	if report.Window != BuildWindowed ||
		!report.Lean ||
		!slices.Contains(entries, "content notes.txt") ||
		slices.Contains(entries, "content go.mod") ||
		!slices.Equal(asked, []string{"lean "}) {
		test.Errorf(
			"a windowed lean build of build_cache's own: taken as %q, entries %q, recipes asked %q; want the lean recipe alone",
			report.Window,
			entries,
			asked,
		)
	}
	report, entries, asked = run(&leanBuild{caller: runtimeCaller}, false)
	if report.Window != BuildWindowed ||
		!report.Lean ||
		!slices.Contains(entries, "content go.sum") ||
		slices.Contains(entries, "content go.mod") ||
		!slices.Equal(asked, []string{"lean " + runtimeCaller}) {
		test.Errorf(
			"a windowed build of a lean caller naming its census: taken as %q, entries %q, recipes asked %q; want its window and its own lean recipe",
			report.Window,
			entries,
			asked,
		)
	}
	report, entries, asked = run(&leanBuild{caller: agreementCaller}, false)
	if report.Window != BuildWindowed ||
		report.Lean ||
		!slices.Contains(entries, "content go.mod") ||
		slices.Contains(entries, "content go.sum") ||
		!slices.Equal(asked, []string{"whole"}) {
		test.Errorf(
			"a windowed build of a lean caller naming no census: taken as %q, entries %q, recipes asked %q; want its window and the binary's whole recipe",
			report.Window,
			entries,
			asked,
		)
	}
	for name, lean := range map[string]*leanBuild{
		"a build that isn't lean":               nil,
		"a lean build whose window opened late": {},
	} {
		_, entries, asked := run(lean, lean != nil)
		if !slices.Contains(entries, "content go.mod") ||
			slices.Contains(entries, "content notes.txt") ||
			!slices.Equal(asked, []string{"whole"}) {
			test.Errorf("%s: entries %q, recipes asked %q; want the binary's whole recipe", name, entries, asked)
		}
	}
	// One process settling build_cache's own lean build and runtime_products': each its own caller's recipe, asked
	// once.
	rig := newRig(test)
	var askedTogether []string
	stub(&askedTogether)
	other := Inputs{Name: "archive", Files: []string{"source"}, Flags: []string{"-DARCHIVE"}, Toolchain: port.Toolchain}
	product(test, port, building("port"), &leanBuild{})
	product(test, other, building("archive"), &leanBuild{caller: runtimeCaller})
	builds := rig.built(test)
	for _, name := range []string{"port", "archive"} {
		rig.window(builds[name].Build, func() { rig.open(rig.pid, "source/a.c") })
	}
	if settlement := rig.settle(test); len(settlement.Settled) != 2 {
		test.Fatalf("settled %q, refused %q; want both", settlement.Settled, settlement.Refused)
	}
	own, archive := rig.entries(test, builds["port"].NameKey), rig.entries(test, builds["archive"].NameKey)
	if !slices.Contains(own, "content notes.txt") ||
		slices.Contains(own, "content go.sum") ||
		!slices.Contains(archive, "content go.sum") ||
		slices.Contains(archive, "content notes.txt") ||
		len(askedTogether) != 2 ||
		!slices.Contains(askedTogether, "lean ") ||
		!slices.Contains(askedTogether, "lean "+runtimeCaller) {
		test.Errorf(
			"one process's two lean builds: build_cache's own %q, runtime_products' %q, recipes asked %q; want each its own caller's",
			own,
			archive,
			askedTogether,
		)
	}
}

// A runtime archive's settled key moves with every package runtime_products imports, and never with a package of the
// tree outside its import closure (Node's must 1 on #gr5y0yf item 1): its lean recipe is derived from the caller's
// imports as the build settles (leanRecipeOf), never named. In a tree of its own, runtime_products imports
// go/compiler/native, which imports go/compiler/ir, and go/compiler/lower sits beside them, imported only by a file of
// native a build tag leaves out: an edit of native or of ir, or a file added to ir, moves the key, and an edit of lower
// leaves it. The closure is listed under the settling binary's own build settings, by the function that lists its whole
// recipe (recipeListed): under -tags=fancy, which compiles the tagged file in, the same edit of lower moves the key.
// Mutants that each fail it: the caller listed without what it links; the caller's lean recipe swapped for
// build_cache's own; the lean listing run without the binary's settings.
// Not parallel: newRig, and it replaces leanRecipeFor.
func TestARuntimeArchivesKeyMovesWithItsImportClosureAlone(test *testing.T) {
	caller := modulePath + "/go/compiler/native/runtime_products"
	tree := map[string]string{
		"go/compiler/build_cache/buildcache.go":                  "package build_cache\n",
		"go/compiler/native/runtime_products/runtimeproducts.go": "package runtime_products\n\nimport _ \"github.com/system-inc/adamic/go/compiler/native\"\n",
		"go/compiler/native/native.go":                           "package native\n\nimport _ \"github.com/system-inc/adamic/go/compiler/ir\"\n",
		"go/compiler/ir/ir.go":                                   "package ir\n",
		"go/compiler/lower/lower.go":                             "package lower\n",
		"go/compiler/native/fancy.go":                            "//go:build fancy\n\npackage native\n\nimport _ \"github.com/system-inc/adamic/go/compiler/lower\"\n",
	}
	settledUnder := func(settings []string, edited map[string]string) string {
		test.Helper()
		rig := newRig(test)
		// The rig journals no process, so the settling binary is named as a test binary's would be, with settings.
		leanRecipeFor = func(root, called string, process journalEntry) recipe {
			process.Package, process.Settings = buildcachePackage+".test", settings
			return leanRecipeOf(root, called, process)
		}
		for name, content := range tree {
			write(test, rig.root, name, content)
		}
		for name, content := range edited {
			write(test, rig.root, name, content)
		}
		gitIn(test, rig.root, "add", ".")
		gitIn(test, rig.root, "commit", "-q", "-m", "packages")
		forgetTracked()
		product(test, port, building("built"), &leanBuild{caller: caller})
		build := rig.built(test)["port"]
		rig.window(build.Build, func() { rig.open(rig.pid, "source/a.c") })
		settlement := rig.settle(test)
		for _, report := range settlement.Reports {
			if report.Outcome == ReportSettled && report.Lean {
				return report.Key
			}
		}
		test.Fatalf("no lean settlement: settled %q, refused %q", settlement.Settled, settlement.Refused)
		return ""
	}
	settled := func(edited map[string]string) string {
		test.Helper()
		return settledUnder(nil, edited)
	}
	base := settled(nil)
	for name, edited := range map[string]map[string]string{
		"an edit of go/compiler/native, which runtime_products imports": {
			"go/compiler/native/native.go": tree["go/compiler/native/native.go"] + "\nconst Edited = 1\n",
		},
		"an edit of go/compiler/ir, which go/compiler/native imports": {
			"go/compiler/ir/ir.go": "package ir\n\nconst Edited = 1\n",
		},
		"an empty file added to go/compiler/ir": {"go/compiler/ir/added.go": "package ir\n"},
	} {
		if key := settled(edited); key == base {
			test.Errorf("%s left the archive's key at %s", name, base[:12])
		}
	}
	if key := settled(
		map[string]string{"go/compiler/lower/lower.go": "package lower\n\nconst Edited = 1\n"},
	); key != base {
		test.Errorf(
			"an edit of go/compiler/lower, outside runtime_products' import closure, moved the archive's key from %s to %s",
			base[:12],
			key[:12],
		)
	}
	fancy := []string{"-tags=fancy"}
	if tagged, key := settledUnder(fancy, nil), settledUnder(
		fancy,
		map[string]string{"go/compiler/lower/lower.go": "package lower\n\nconst Edited = 1\n"},
	); key == tagged {
		test.Errorf(
			"under -tags=fancy, which compiles native's tagged file and its import of go/compiler/lower in, an edit of lower left the archive's key at %s",
			tagged[:12],
		)
	}
}

// A lean caller opens the lean recipe to its builds only by naming its census (#gr5y0yf item 1, Node's condition 1),
// and every test its census names is one its package's test binary runs on the line: a top-level func Test<Name>(t
// *testing.T) in a _test.go file of that package, one go builds for linux/amd64. An entry naming none fails closed, to
// the whole recipe (leanRecipeTaken), and so does any package that isn't a lean caller. runtime_products' census names
// both its tests, its build's reach and its path's reads, since either alone leaves the gate open without the other's
// proof. Mutants that each fail it: an entry naming a census test that doesn't exist, or a renamed one, as
// TestTheArchivesBuildPathReadsOnlyWhatItsKeyHolds renamed in census_test.go; one naming a test in a file built for
// another platform; one naming a function that isn't a test; runtime_products' census without its path's test;
// leanRecipeTaken true for a caller naming no census test.
func TestEveryLeanCallersCensusIsATestOfItsPackage(test *testing.T) {
	test.Parallel()
	root := repositoryRootForTest(test)
	for _, caller := range leanCallers {
		if len(caller.census.tests) == 0 {
			if leanRecipeTaken(modulePath + "/" + caller.packageDirectory) {
				test.Errorf("%s names no census and takes the lean recipe", caller.packageDirectory)
			}
			continue
		}
		for _, testCase := range caller.census.tests {
			if why := censusMissing(root, caller.census.packageDirectory, testCase); why != "" {
				test.Errorf(
					"%s names its census %s %s, which %s",
					caller.packageDirectory,
					caller.census.packageDirectory,
					testCase,
					why,
				)
			}
		}
		if !leanRecipeTaken(modulePath + "/" + caller.packageDirectory) {
			test.Errorf("%s names its census and keeps the whole recipe", caller.packageDirectory)
		}
	}
	runtimeproducts := slices.IndexFunc(
		leanCallers,
		func(reviewed leanCaller) bool {
			return reviewed.packageDirectory == "go/compiler/native/runtime_products"
		},
	)
	for _, want := range []string{
		"TestTheRuntimeBuildReachesOnlyItsDeclaredFiles",
		"TestTheArchivesBuildPathReadsOnlyWhatItsKeyHolds",
	} {
		if runtimeproducts < 0 || !slices.Contains(leanCallers[runtimeproducts].census.tests, want) {
			test.Errorf("runtime_products' census doesn't name %s", want)
		}
	}
	countproducts := slices.IndexFunc(
		leanCallers,
		func(reviewed leanCaller) bool { return reviewed.packageDirectory == "go/tests/oracle/count_products" },
	)
	for _, want := range []string{
		"TestTheCountBuildReachesOnlyItsDeclaredFiles",
		"TestTheCountProductsPathReadsOnlyWhatItsKeyHolds",
	} {
		if countproducts < 0 || !slices.Contains(leanCallers[countproducts].census.tests, want) {
			test.Errorf("count_products' census doesn't name %s", want)
		}
	}
	if !leanRecipeTaken("") || leanRecipeTaken(modulePath+"/go/compiler/lower") {
		test.Error("build_cache's own build must take the lean recipe, and a package that isn't a lean caller never")
	}
	// The check itself, on a package of its own.
	fixture := test.TempDir()
	write(
		test,
		fixture,
		"census/census_test.go",
		"package census\n\nimport \"testing\"\n\nfunc TestTheCensus(t *testing.T) {}\n\nfunc helperCensus(t *testing.T) {}\n",
	)
	write(
		test,
		fixture,
		"census/darwin_test.go",
		"//go:build darwin\n\npackage census\n\nimport \"testing\"\n\nfunc TestOnTheMac(t *testing.T) {}\n",
	)
	write(
		test,
		fixture,
		"census/census.go",
		"package census\n\nimport \"testing\"\n\nfunc TestInTheLibrary(t *testing.T) {}\n",
	)
	if why := censusMissing(fixture, "census", "TestTheCensus"); why != "" {
		test.Errorf("a census that runs: %s", why)
	}
	for _, missing := range []string{"TestNoSuchCensus", "TestOnTheMac", "helperCensus", "TestInTheLibrary"} {
		if censusMissing(fixture, "census", missing) == "" {
			test.Errorf("%s was taken for a census its package runs", missing)
		}
	}
	if censusMissing(fixture, "nowhere", "TestTheCensus") == "" {
		test.Error("a census in a package that isn't there was taken")
	}
}

// censusMissing says why test, one a census names, isn't a test pkg's test binary runs on the line (linux/amd64), under
// root, or "" when it is one: a func with test's name, no receiver, no type parameters and one *testing.T parameter, in
// a _test.go file of pkg's directory that go builds there.
func censusMissing(root, packagePath, test string) string {
	directory := filepath.Join(root, filepath.FromSlash(packagePath))
	entries, readDirectoryError := os.ReadDir(directory)
	if readDirectoryError != nil {
		return "is in no package there: " + readDirectoryError.Error()
	}
	if !strings.HasPrefix(test, "Test") {
		return "isn't named as a test"
	}
	line := build.Default
	line.GOOS, line.GOARCH = "linux", "amd64"
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		if matched, matchFileError := line.MatchFile(directory, entry.Name()); matchFileError != nil || !matched {
			continue
		}
		file, parseFileError := parser.ParseFile(
			token.NewFileSet(),
			filepath.Join(directory, entry.Name()),
			nil,
			parser.SkipObjectResolution,
		)
		if parseFileError != nil {
			return "can't be read: " + parseFileError.Error()
		}
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Name.Name != test || function.Recv != nil || function.Type.TypeParams != nil {
				continue
			}
			parameters := function.Type.Params.List
			if len(parameters) == 1 &&
				len(parameters[0].Names) <= 1 &&
				types.ExprString(parameters[0].Type) == "*testing.T" &&
				function.Type.Results == nil {
				return ""
			}
			return "isn't a test: its signature isn't func(*testing.T)"
		}
	}
	return "isn't a test of a _test.go file go builds for linux/amd64 there"
}

// A lean build's recipe is the code that makes it, from the tree (leanRecipeOf): build_cache and every package of the
// tree it links, each by every non-test file, and a lean caller's package with its whole import closure (Node's must 1
// on
// #gr5y0yf item 1). So a runtime archive keys runtime_products, go/compiler/toolchain, build_cache's gobuild.go
// (goProduct's closure and withOutsideHeaders, which run a go build) and every package runtime_products links,
// go/compiler/native_runtime and compiler_job_server among them, and never the compiler, which runtime_products no
// longer links (go/compiler/native, ir and flow, #tb722h2 H2), nor the settling binary's own: go/tests/oracle's and
// go/compiler/lower's files, or a dependency's test files. build_cache's own lean build keys no caller and build_cache
// whole too, and a process naming no package is refused, as recipeOf refuses it. Mutants that each fail it: the caller
// listed without what it links; build_cache keyed by its make files alone; the caller left out; the refusal dropped.
func TestALeanRecipeIsTheCodeThatMakesTheBuild(test *testing.T) {
	test.Parallel()
	root := repositoryRootForTest(test)
	caller := modulePath + "/go/compiler/native/runtime_products"
	paths := func(code recipe) []string {
		test.Helper()
		if code.reason != "" {
			test.Fatalf("no recipe: %s", code.reason)
		}
		var listed []string
		for _, entry := range code.entries {
			listed = append(listed, entry.Kind+" "+entry.Path)
		}
		sort.Strings(listed)
		return listed
	}
	settling := journalEntry{Package: caller + ".test"}
	lean, own := paths(
		leanRecipeOf(root, caller, settling),
	), paths(leanRecipeOf(root, "", journalEntry{Package: buildcachePackage + ".test"}))
	whole := paths(recipeOf(root, settling))
	if refused := leanRecipeOf(
		root,
		caller,
		journalEntry{Executable: "/tmp/go-build1/b001/exe/main"},
	); refused.reason == "" {
		test.Errorf("a process naming no package has a lean recipe: %d entries", len(refused.entries))
	}
	has := func(listed []string, prefix string) bool {
		return slices.ContainsFunc(listed, func(entry string) bool { return strings.HasPrefix(entry, prefix) })
	}
	for _, want := range []string{
		"content go/compiler/build_cache/make_go.go",
		"content go/compiler/build_cache/gobuild.go",
		"content go/compiler/build_cache/settle.go",
		"content go/compiler/toolchain/",
		"content go/compiler/native/runtime_products/runtimeproducts.go",
		"package listing go/compiler/native/runtime_products",
		"module graph work",
		"content go/compiler/native_runtime/library.go",
		"content go/compiler/compiler_job_server/",
	} {
		if !has(lean, want) {
			test.Errorf("a runtime archive's lean recipe lacks %q: %q", want, lean)
		}
	}
	for _, unwanted := range []string{
		"content go/tests/oracle/",
		"content go/compiler/lower/",
		"content go/compiler/native/runtime_products/census_test.go",
		"content go/compiler/native_runtime/library_test.go",
		"content go/compiler/build_cache/precise_test.go",
		"content go/compiler/native/emit_expressions.go",
		"content go/compiler/ir/",
		"content go/internal/flow/",
		"package listing go/compiler/ir",
	} {
		if has(lean, unwanted) {
			test.Errorf("a runtime archive's lean recipe holds %q", unwanted)
		}
	}
	if has(own, "content go/compiler/native/runtime_products/") ||
		!has(own, "content go/compiler/build_cache/gobuild.go") {
		test.Errorf("build_cache's own lean recipe: %q", own)
	}
	if !has(whole, "content go/compiler/native/emit_expressions.go") {
		test.Errorf("the settling binary's whole recipe lacks the compiler: %q", whole)
	}
}

// A lean build is build_cache's own when build_cache asks for it, a reviewed caller's when one of leanCallers does, and
// no lean build when any other package does: its code is unreviewed, so it keeps the whole recipe. The caller is read
// from the runtime's spelling of a function. Mutant: an unreviewed caller's build made lean.
func TestALeanBuildIsBuildcachesOrAReviewedCallers(test *testing.T) {
	test.Parallel()
	for symbol, want := range map[string]string{
		"github.com/system-inc/adamic/go/compiler/native/runtime_products.Build.func1": modulePath +
			"/go/compiler/native/runtime_products",
		"github.com/system-inc/adamic/go/compiler/build_cache.goProduct":          buildcachePackage,
		"github.com/system-inc/adamic/go/compiler/build_cache.(*goRequest).build": buildcachePackage,
		"main.main": "main",
	} {
		if got := functionPackage(symbol); got != want {
			test.Errorf("%s is %q's, want %q", symbol, got, want)
		}
	}
	if lean := leanBuildOf(buildcachePackage); lean == nil || lean.caller != "" {
		test.Errorf("build_cache's own build: %+v", lean)
	}
	if lean := leanBuildOf(
		modulePath + "/go/compiler/native/runtime_products",
	); lean == nil || lean.caller != modulePath+"/go/compiler/native/runtime_products" {
		test.Errorf("a reviewed caller's build: %+v", lean)
	}
	if lean := leanBuildOf(modulePath + "/go/compiler/lower"); lean != nil {
		test.Errorf("an unreviewed caller's build is lean: %+v", lean)
	}
}

// A settled product whose name key ADAMIC_BUILD_AUDIT_KEYS lists is rebuilt on its local hit under the process's own
// temporary directory and compared, and the audit line Loom reads says clean or mismatch, keeping the rebuilt copy on a
// mismatch (#earlycut's sampled key check). A name key it doesn't list is never rebuilt, and a list named that can't be
// read fails the lookup. Mutants that each fail it: the audit skipped on a hit; the rebuild placed beside the product;
// an unlisted name key audited; an unreadable list noted and passed over.
// Not parallel: newRig.
func TestAListedProductIsRebuiltAndComparedOnItsLocalHit(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() { rig.open(rig.pid, "source/a.c") })
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	temporary, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	test.Setenv("TMPDIR", temporary)
	look := func(listed string, content string) string {
		test.Helper()
		forgetHeldForLife()
		keys := filepath.Join(test.TempDir(), "keys")
		if writeError := os.WriteFile(keys, []byte(listed+"\n"), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		test.Setenv("ADAMIC_BUILD_AUDIT_KEYS", keys)
		log := filepath.Join(test.TempDir(), "builds.log")
		test.Setenv("ADAMIC_BUILD_LOG", log)
		var rebuilt []string
		if _, getError := Get(port, func(directory string) error {
			rebuilt = append(rebuilt, directory)
			return building(content)(directory)
		}); getError != nil {
			test.Fatal(getError)
		}
		for _, directory := range rebuilt {
			if !strings.HasPrefix(directory, temporary+string(filepath.Separator)) {
				test.Errorf("rebuilt at %s, beside the product, not under the process's temporary directory", directory)
			}
		}
		lines, readError := os.ReadFile(log)
		if readError != nil {
			test.Fatal(readError)
		}
		return string(lines)
	}
	if lines := look(
		build.NameKey,
		"built",
	); !regexp.MustCompile(`(?m)^audit port [0-9a-f]{64} clean [0-9a-f]{64}$`).MatchString(lines) {
		test.Errorf("a listed product rebuilt alike: census %q, want a clean audit line", lines)
	}
	lines := look(build.NameKey, "built differently")
	match := regexp.MustCompile(
		`(?m)^audit port [0-9a-f]{64} mismatch ([0-9a-f]{64}) ([0-9a-f]{64}) (.+)$`,
	).FindStringSubmatch(lines)
	if match == nil || match[1] == match[2] {
		test.Fatalf("a listed product rebuilt otherwise: census %q, want a mismatch audit line", lines)
	}
	if kept, readError := os.ReadFile(
		filepath.Join(match[3], "product"),
	); readError != nil || string(kept) != "built differently" {
		test.Errorf("the rebuilt copy isn't kept at %s: %q, %v", match[3], kept, readError)
	}
	if lines := look(strings.Repeat("0", 64), "built differently"); strings.Contains(lines, "audit ") {
		test.Errorf("an unlisted product was audited: census %q", lines)
	}
	// A list named that can't be read fails the lookup, naming it, never an audit of nothing that reads clean.
	forgetHeldForLife()
	missing := filepath.Join(test.TempDir(), "no-such-list")
	test.Setenv("ADAMIC_BUILD_AUDIT_KEYS", missing)
	if _, getError := Get(port, building("built")); getError == nil || !strings.Contains(getError.Error(), missing) {
		test.Errorf("a lookup under an unreadable audit list: %v, want an error naming %s", getError, missing)
	}
}

// Under ADAMIC_BUILD_LEAN=off, Loom's switch while a lean mismatch is open, no build is lean: build_cache's own and a
// reviewed caller's alike take the whole recipe. Mutant: the switch unread.
// Not parallel: test.Setenv.
func TestNoBuildIsLeanWhileLoomTurnsLeanOff(test *testing.T) {
	for _, caller := range []string{buildcachePackage, modulePath + "/go/compiler/native/runtime_products"} {
		if leanBuildOf(caller) == nil {
			test.Fatalf("%s's build isn't lean with lean on", caller)
		}
	}
	test.Setenv("ADAMIC_BUILD_LEAN", "off")
	for _, caller := range []string{buildcachePackage, modulePath + "/go/compiler/native/runtime_products"} {
		if lean := leanBuildOf(caller); lean != nil {
			test.Errorf("%s's build is lean under ADAMIC_BUILD_LEAN=off: %+v", caller, lean)
		}
	}
}

// Under ADAMIC_BUILD_LEAN=off a go product's traced build isn't lean: its journal entry, whose Lean is what Settle keys
// the recipe by, says so, as it says lean with the switch on. A go build settled lean under the switch is a set no
// lookup matches, so every test reading it refuses it (tree 62e5604f, Oct 17: 64 product tests fell back; Tests' must
// on cc0d248aa3). Mutants that each fail it: goProduct handing product &leanBuild{} or new(leanBuild) of its own.
// Not parallel: newRig, test.Setenv.
func TestAGoProductIsntLeanWhileLoomTurnsLeanOff(test *testing.T) {
	built := func(lean string) journalEntry {
		test.Helper()
		rig := newRig(test)
		write(test, rig.root, "hello/main.go", "package main\n\nfunc main() {}\n")
		gitIn(test, rig.root, "add", ".")
		gitIn(test, rig.root, "commit", "-q", "-m", "hello")
		forgetInputs()
		test.Cleanup(forgetInputs)
		test.Setenv("ADAMIC_BUILD_LEAN", lean)
		GoBuild(test, "hello", "./hello", nil)
		for _, entry := range rig.built(test) {
			if strings.Contains(entry.Name, "./hello") {
				return entry
			}
		}
		test.Fatalf("no traced build of ./hello journaled: %v", rig.built(test))
		return journalEntry{}
	}
	if entry := built(""); !entry.Lean {
		test.Fatalf("a go product's traced build with lean on isn't lean: %+v", entry)
	}
	if entry := built("off"); entry.Lean {
		test.Errorf(
			"a go product's traced build is lean under ADAMIC_BUILD_LEAN=off, so no lookup would match it: %+v",
			entry,
		)
	}
}

// Only leanBuildOf makes a lean build, so Loom's switch reaches every build. A lint beside
// TestAGoProductIsntLeanWhileLoomTurnsLeanOff, which is the proof: it reads the syntax only, so a leanBuild made
// another way (a variable's address) gets past it. Mutant: goProduct handing product &leanBuild{} or new(leanBuild).
func TestOnlyLeanBuildOfMakesALeanBuild(test *testing.T) {
	test.Parallel()
	entries, readDirectoryError := os.ReadDir(".")
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	var made []string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		fileSet := token.NewFileSet()
		file, parseFileError := parser.ParseFile(fileSet, name, nil, parser.SkipObjectResolution)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if ok && function.Recv == nil && function.Name.Name == "leanBuildOf" {
				continue
			}
			ast.Inspect(declaration, func(node ast.Node) bool {
				leanBuildType := func(expression ast.Expr) bool {
					named, ok := expression.(*ast.Ident)
					return ok && named.Name == "leanBuild"
				}
				switch node := node.(type) {
				case *ast.CompositeLit:
					if leanBuildType(node.Type) {
						made = append(made, fileSet.Position(node.Pos()).String())
					}
				case *ast.CallExpr:
					if called, ok := node.Fun.(*ast.Ident); ok &&
						called.Name == "new" &&
						len(node.Args) == 1 &&
						leanBuildType(node.Args[0]) {
						made = append(made, fileSet.Position(node.Pos()).String())
					}
				}
				return true
			})
		}
	}
	if len(made) > 0 {
		test.Errorf("a leanBuild made outside leanBuildOf, which ADAMIC_BUILD_LEAN=off never reaches: %v", made)
	}
}

// Under ADAMIC_BUILD_LEAN=off no lean read set is matched (#earlycut, Node's ruling on Mentat's M4): a product stored
// under a lean set is a hit with lean on and a miss with it off, so the switch is the mass rekey Loom's page says. A
// found product's report says whether its set is lean, so Loom's sample draws from hits too. Mutants that each fail it:
// the lookup ignoring the switch; a found product's report never lean.
// Not parallel: newRig, test.Setenv.
func TestALeanReadSetIsNeverMatchedWhileLoomTurnsLeanOff(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() { rig.open(rig.pid, "source/a.c") })
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	var key string
	if withReadsError := withReads(rig.cache, build.NameKey, func(file *readsFile) error {
		file.Sets[0].Lean, key = true, file.Sets[0].Key
		return nil
	}); withReadsError != nil {
		test.Fatal(withReadsError)
	}
	if !leanSet(rig.cache, build.NameKey, key) || leanSet(rig.cache, build.NameKey, strings.Repeat("0", 64)) {
		test.Fatalf(
			"leanSet of the lean set %s: %v; of a key no set stores: %v",
			key[:12],
			leanSet(rig.cache, build.NameKey, key),
			leanSet(rig.cache, build.NameKey, strings.Repeat("0", 64)),
		)
	}
	// A traced run that finds it reports it lean.
	forgetHeldForLife()
	if _, getError := Get(port, func(string) error { return errors.New("found, never built") }); getError != nil {
		test.Fatal(getError)
	}
	foundLean := false
	for _, report := range rig.settle(test).Reports {
		if report.Outcome == ReportFound && report.NameKey == build.NameKey && report.Key == key {
			foundLean = report.Lean
		}
	}
	if !foundLean {
		test.Fatal("a product found under a lean set isn't reported lean")
	}
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	look := func() int {
		test.Helper()
		forgetHeldForLife()
		builds := 0
		if _, getError := Get(port, func(directory string) error {
			builds++
			return building("built")(directory)
		}); getError != nil {
			test.Fatal(getError)
		}
		return builds
	}
	if builds := look(); builds != 0 {
		test.Fatalf("a lean set with lean on: built %d times, want a hit", builds)
	}
	test.Setenv("ADAMIC_BUILD_LEAN", "off")
	if builds := look(); builds != 1 {
		test.Fatalf("a lean set under ADAMIC_BUILD_LEAN=off: built %d times, want a miss", builds)
	}
}

// A union is lean only when every set in it is (#earlycut): a lean set folded with an earlier whole one that still
// values keys by the whole recipe's reads too, so it isn't lean; folded with a lean one, it is. Mutant: the new set's
// Lean kept whatever it folds.
// Not parallel: newRig.
func TestAUnionIsLeanOnlyWhenEverySetInItIs(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() { rig.open(rig.pid, "source/a.c") })
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	file, loadReadsError := loadReads(rig.cache, build.NameKey)
	if loadReadsError != nil || len(file.Sets) != 1 || file.Sets[0].Lean {
		test.Fatalf("the settled whole set: %+v (%v)", file.Sets, loadReadsError)
	}
	union := func() bool {
		test.Helper()
		set, _, _, recordUnionError := recordUnion(
			rig.root,
			rig.cache,
			build.NameKey,
			"port",
			readSet{Entries: slices.Clone(file.Sets[0].Entries), Lean: true},
			func(string) string { return "" },
		)
		if recordUnionError != nil {
			test.Fatal(recordUnionError)
		}
		return set.Lean
	}
	if union() {
		test.Fatal("a lean set folded with a whole one is lean")
	}
	if withReadsError := withReads(rig.cache, build.NameKey, func(file *readsFile) error {
		file.Sets[0].Lean = true
		return nil
	}); withReadsError != nil {
		test.Fatal(withReadsError)
	}
	if !union() {
		test.Fatal("a lean set folded with a lean one isn't lean")
	}
}
