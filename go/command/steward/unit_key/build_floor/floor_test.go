package build_floor

import (
	"path"
	"strings"
	"testing"
)

// A test that runs go test -c on a package its key doesn't hold keys its unit on the whole tree, and the site is said
// by its file and line: b is neither the unit's, nor in its closure, nor a declared compiler.
func TestAUnitWhoseTestBuildsAnUndeclaredPackageKeysWide(test *testing.T) {
	test.Parallel()
	source := floorTestSource(`exec.Command("go", "test", "-c", "../b").Run() // LBuild`)
	verdict := floorJudge(test, floorFiles(source, map[string]string{"b/b.go": "package b\n"}), floorUnit(nil))
	assertFloorWide(test, verdict, source, floorWideWant{
		marker:   "LBuild",
		call:     "exec.Command",
		whyParts: []string{"it builds b, a package's tests its key doesn't hold (b/b.go isn't read)"},
	})
	assertFloorLists(test, verdict, 0, nil, nil)
}

// A test that builds its own declared compiler's tests keeps the key as it is: the declaration covers the compiler's
// directory, its test file included, which no read of the unit's names here. The same build without the declaration is
// wide, which shows the declaration is what covers it.
func TestAUnitWhoseTestBuildsItsDeclaredCompilerKeysNarrow(test *testing.T) {
	test.Parallel()
	source := floorTestSource(`exec.Command("go", "test", "-c", "../compiler").Run() // LBuild`)
	files := floorFiles(source, map[string]string{
		"compiler/compiler.go":      "package compiler\n",
		"compiler/compiler_test.go": "package compiler\n",
	})
	floor := New(floorCheckout(test, files), floorBaseline(test, `{}`))

	declared := floorUnit(nil, "compiler/compiler.go")
	declared.Compilers = []string{floorModule + "/compiler"}
	verdict := floor.Judge(declared)
	assertFloorWide(test, verdict, source)
	assertFloorLists(test, verdict, 0, nil, nil)

	undeclared := floor.Judge(floorUnit(nil, "compiler/compiler.go"))
	assertFloorWide(test, undeclared, source, floorWideWant{
		marker: "LBuild",
		call:   "exec.Command",
		whyParts: []string{
			"it builds compiler, a package's tests its key doesn't hold (compiler/compiler_test.go isn't read)",
		},
	})
	assertFloorLists(test, undeclared, 0, nil, nil)
}

// A package in the unit's closure is covered for a build of it, even by a file the closure leaves out, and not for a
// build of its tests: a closure holds no test file of a package but the unit's own.
func TestAClosurePackageCoversItsBuildAndNotItsTestBuild(test *testing.T) {
	test.Parallel()
	source := floorTestSource(
		`exec.Command("go", "build", "../b").Run() // LBuild`,
		`exec.Command("go", "test", "-c", "../b").Run() // LTest`,
	)
	files := floorFiles(source, map[string]string{
		"b/b.go":      "package b\n",
		"b/b_test.go": "package b\n",
		"b/other.go":  "package b\n",
	})
	verdict := floorJudge(test, files, floorUnit([]string{"b/b.go"}))
	assertFloorWide(test, verdict, source, floorWideWant{
		marker:   "LTest",
		call:     "exec.Command",
		whyParts: []string{"it builds b, a package's tests its key doesn't hold (b/b_test.go isn't read)"},
	})
	assertFloorLists(test, verdict, 0, nil, nil)
}

// A go argument the walker can't read could name any package, so it keys wide, said unread. The baseline holds nothing,
// so the site is wide at once and says its baseline doesn't hold it.
func TestAGoArgumentTheFloorCantReadKeysWide(test *testing.T) {
	test.Parallel()
	source := floorTestSource(`exec.Command("go", "build", os.Getenv("PACKAGE")).Run() // LBuild`)
	verdict := floorJudge(test, floorFiles(source, nil), floorUnit(nil))
	assertFloorWide(test, verdict, source, floorWideWant{
		marker: "LBuild",
		call:   "exec.Command",
		whyParts: []string{
			"unread: an argument of go isn't a constant",
			"a site the floor can't read that its baseline doesn't hold",
		},
	})
	assertFloorLists(test, verdict, 0, nil, nil)
}

// A pattern names every package beneath where it runs, so a go command or a build sink given one keys wide and says it
// is a pattern, never a path found nowhere.
func TestAGoPatternKeysWideAsAPattern(test *testing.T) {
	test.Parallel()
	source := floorTestSource(
		`exec.Command("go", "list", "./...").Run() // LList`,
		`build_cache.GoBuild(test, "out", "./...", nil) // LSink`,
	)
	verdict := floorJudge(test, floorFiles(source, nil), floorUnit(nil))
	assertFloorWide(test, verdict, source,
		floorWideWant{marker: "LList", call: "exec.Command", whyParts: []string{`go builds the pattern "./..."`}},
		floorWideWant{
			marker:   "LSink",
			call:     "build_cache.GoBuild",
			whyParts: []string{`it builds the pattern "./..."`},
		},
	)
	assertFloorLists(test, verdict, 0, nil, nil)
}

// A floor reads a package directory by its files' content, never by its name: a's test file rewritten in place from a
// covered build to an uncovered one is walked again by the same floor and keys wide.
func TestAFloorReadsAFileAgainWhenItsContentMoves(test *testing.T) {
	test.Parallel()
	covered := floorTestSource(`exec.Command("go", "test", "-c", "../compiler").Run() // LBuild`)
	uncovered := floorTestSource(`exec.Command("go", "test", "-c", "../b").Run() // LBuild`)
	checkout := floorCheckout(test, floorFiles(covered, map[string]string{
		"b/b.go":               "package b\n",
		"compiler/compiler.go": "package compiler\n",
	}))
	unit := floorUnit(nil, "compiler/compiler.go")
	unit.Compilers = []string{floorModule + "/compiler"}
	floor := New(checkout, floorBaseline(test, `{}`))

	before := floor.Judge(unit)
	assertFloorWide(test, before, covered)
	assertFloorLists(test, before, 0, nil, nil)

	floorWriteFile(test, checkout.Root, "a/floor_test.go", uncovered)
	after := floor.Judge(unit)
	assertFloorWide(test, after, uncovered, floorWideWant{
		marker:   "LBuild",
		call:     "exec.Command",
		whyParts: []string{"it builds b, a package's tests its key doesn't hold (b/b.go isn't read)"},
	})
	assertFloorLists(test, after, 0, nil, nil)
}

// A floor that can't read what it needs keys the unit wide, naming why, and returns: a Go file of the closure that
// isn't there, and a checkout whose root holds no go.mod naming its module, each give one site of the floor itself.
func TestAUnitWhoseSourcesCantBeReadKeysWideAndTheFloorNeverFails(test *testing.T) {
	test.Parallel()
	source := floorTestSource(`exec.Command("go", "version").Run()`)
	for _, row := range []struct {
		name  string
		files map[string]string
		unit  Unit
		why   string
	}{
		{
			name:  "a Go file of the closure that isn't there",
			files: floorFiles(source, nil),
			unit:  floorUnit([]string{"a/missing.go"}),
			why:   "read a/missing.go",
		},
		{
			name:  "a root whose go.mod names no module",
			files: floorFiles(source, map[string]string{"go.mod": ""}),
			unit:  floorUnit(nil),
			why:   "the checkout's root holds no go.mod naming its module",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			verdict := floorJudge(test, row.files, row.unit)
			if len(verdict.Wide) != 1 {
				test.Fatalf("%d wide sites, want 1: %v", len(verdict.Wide), verdict.Wide)
			}
			got := verdict.Wide[0]
			if want := (Site{Package: floorPackage, Call: "the floor", Why: got.Why}); got != want {
				test.Errorf("site %+v, want %+v", got, want)
			}
			prefix := "couldn't read the unit's sources: "
			if !strings.HasPrefix(got.Why, prefix) || !strings.Contains(got.Why, row.why) {
				test.Errorf("why %q, want it to start %q and say %q", got.Why, prefix, row.why)
			}
			assertFloorLists(test, verdict, 0, nil, nil)
		})
	}
}

// The sinks' own packages, build_cache and toolchain, are walked for what their callers import and never judged: their
// execs are what a site's call runs, judged at the site. A package beside them whose name only starts alike is judged.
func TestTheSinkPackagesAreWalkedAndNeverJudged(test *testing.T) {
	test.Parallel()
	source := floorTestSource(`build_cache.GoTest(test, "", "out", "./a", nil) // LCovered`)
	for _, row := range []struct {
		directory string
		sink      bool
	}{
		{directory: "go/compiler/build_cache", sink: true},
		{directory: "go/compiler/build_cache/internal", sink: true},
		{directory: "go/compiler/toolchain", sink: true},
		{directory: "go/compiler/build_cache_extra", sink: false},
	} {
		test.Run(row.directory, func(test *testing.T) {
			test.Parallel()
			sinkSource := "package " + path.Base(row.directory) + "\n\n" +
				"import (\n\t\"os\"\n\t\"os/exec\"\n)\n\n" +
				"func Run() {\n\texec.Command(\"go\", \"build\", os.Getenv(\"X\")).Run() // LSite\n}\n"
			files := floorFiles(source, map[string]string{
				"go.mod":                "module github.com/system-inc/adamic\n",
				row.directory + "/x.go": sinkSource,
				// a's test file imports it, so go lists it in a's closure.
				"go/compiler/build_cache/build_cache.go": "package build_cache\n",
			})
			unit := floorUnit([]string{row.directory + "/x.go", "go/compiler/build_cache/build_cache.go"})
			unit.Package, unit.Module = "github.com/system-inc/adamic/a", "github.com/system-inc/adamic"
			verdict := floorJudge(test, files, unit)
			if row.sink {
				assertFloorWide(test, verdict, source)
			} else {
				if len(verdict.Wide) != 1 {
					test.Fatalf("%d wide sites, want 1: %v", len(verdict.Wide), verdict.Wide)
				}
				assertFloorSite(test, verdict.Wide[0], Site{
					Package:  "github.com/system-inc/adamic/" + row.directory,
					File:     row.directory + "/x.go",
					Line:     floorMarkedLine(test, sinkSource, "LSite"),
					Function: "Run",
					Call:     "exec.Command",
				}, "unread")
			}
			assertFloorLists(test, verdict, 0, nil, nil)
		})
	}
}

// A go command that names no package builds the one where it runs, and where it runs may be the unit's directory, the
// checkout's root or its parent, so each must be covered: the root holds no Go file, so the build is wide. A go command
// that builds nothing, go version, is not.
func TestAGoCommandWithNoPackageBuildsWhereItRuns(test *testing.T) {
	test.Parallel()
	source := floorTestSource(
		`exec.Command("go", "version").Run() // LVersion`,
		`exec.Command("go", "build").Run() // LBuild`,
	)
	verdict := floorJudge(test, floorFiles(source, nil), floorUnit(nil))
	assertFloorWide(test, verdict, source, floorWideWant{
		marker:   "LBuild",
		call:     "exec.Command",
		whyParts: []string{"it builds ., which holds no Go file"},
	})
	assertFloorLists(test, verdict, 0, nil, nil)
}

// A go command given a Dir builds where that says, from the unit's directory, and a Dir that is an absolute path names
// a place the checkout doesn't hold, so the floor can't place the build and keys wide.
func TestAGoCommandRunsInTheDirectoryItIsGiven(test *testing.T) {
	test.Parallel()
	source := floorTestSource(
		`relative := exec.Command("go", "build", ".") // LRelative`,
		`relative.Dir = "../b"`,
		`relative.Run()`,
		`absolute := exec.Command("go", "build", ".") // LAbsolute`,
		`absolute.Dir = "/elsewhere"`,
		`absolute.Run()`,
	)
	files := floorFiles(source, map[string]string{"b/b.go": "package b\n"})
	relativeWant := floorWideWant{
		marker:   "LRelative",
		call:     "exec.Command",
		whyParts: []string{"it builds b, a package its key doesn't hold (b/b.go isn't read)"},
	}
	absoluteWant := floorWideWant{
		marker:   "LAbsolute",
		call:     "exec.Command",
		whyParts: []string{`it runs go in "/elsewhere"`},
	}

	outside := floorJudge(test, files, floorUnit(nil))
	assertFloorWide(test, outside, source, relativeWant, absoluteWant)
	assertFloorLists(test, outside, 0, nil, nil)

	inside := floorJudge(test, files, floorUnit([]string{"b/b.go"}))
	assertFloorWide(test, inside, source, absoluteWant)
	assertFloorLists(test, inside, 0, nil, nil)
}

// A function of a package in the closure that runs go on its arguments is a wrapper, and a call to it from the unit's
// test is the site, read at the call with the wrapper's own exec left out: the unit's package reads the closure's
// packages it imports.
func TestAWrapperOfAClosurePackageIsJudgedAtItsCall(test *testing.T) {
	test.Parallel()
	source := floorSource([]string{floorModule + "/b"}, `b.Run("build", "../c") // LCall`)
	files := floorFiles(source, map[string]string{
		"b/b.go": "package b\n\nimport \"os/exec\"\n\nfunc Run(arguments ...string) {\n" +
			"\texec.Command(\"go\", arguments...).Run()\n}\n",
		"c/c.go": "package c\n",
	})
	verdict := floorJudge(test, files, floorUnit([]string{"b/b.go"}))
	assertFloorWide(test, verdict, source, floorWideWant{
		marker:   "LCall",
		call:     floorModule + "/b.Run",
		whyParts: []string{"it builds c, a package its key doesn't hold (c/c.go isn't read)"},
	})
	assertFloorLists(test, verdict, 0, nil, nil)
}

// A file of the closure that is no Go file is no source to walk: the unit's key holds it, and the floor reads the Go
// files beside it.
func TestAClosureFileThatIsNoGoFileIsNotWalked(test *testing.T) {
	test.Parallel()
	source := floorTestSource(`exec.Command("go", "version").Run()`)
	files := floorFiles(source, map[string]string{"a/data.txt": "embedded\n"})
	verdict := floorJudge(test, files, floorUnit([]string{"a/data.txt"}))
	assertFloorWide(test, verdict, source)
	assertFloorLists(test, verdict, 0, nil, nil)
}

// A Go file the closure holds only because a package embeds it is bytes in the unit's binary, never run there: the
// key reads it and the walker doesn't read its sites. The same file outside Unrun is walked, and its build of c's
// tests, which the key doesn't hold, keys the unit wide.
func TestAnEmbeddedGoFileIsReadAndNotWalked(test *testing.T) {
	test.Parallel()
	source := floorTestSource()
	embedded := "package b\n\nimport \"os/exec\"\n\n" +
		"func build() {\n\texec.Command(\"go\", \"test\", \"-c\", \"../c\").Run()\n}\n"
	files := floorFiles(source, map[string]string{
		"b/b.go":      "package b\n",
		"b/b_test.go": embedded,
		"c/c.go":      "package c\n",
	})
	unit := floorUnit([]string{"b/b.go", "b/b_test.go"})
	walked := floorJudge(test, files, unit)
	if len(walked.Wide) != 1 || walked.Wide[0].File != "b/b_test.go" {
		test.Fatalf("with b/b_test.go walked the wide sites are %v, want its build of c's tests", walked.Wide)
	}
	unit.Unrun = []string{"b/b_test.go"}
	verdict := floorJudge(test, files, unit)
	assertFloorWide(test, verdict, source)
	assertFloorLists(test, verdict, 0, nil, nil)
}

// A named tool is covered by name, but an argument the source states whole that names a tracked path the key doesn't
// hold keys the unit wide: a test that hands clang a header directory outside its key passes stale when a header
// moves. It counts alone, joined to -I, after `=`, and as a file; the same argument naming files the key reads, or
// naming no tracked path, keeps the tool covered. Mutants: the rule dropped, and the wide rows stay covered; the -I
// prefix not cut, and the joined row stays covered.
func TestANamedToolsArgumentNamingATrackedPathOutsideTheKeyKeysWide(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name  string
		call  string
		reads []string
		why   string
	}{
		{
			"a directory after -I",
			`exec.Command("clang", "-I", "../b", "x.c").Run() // LTool`,
			nil,
			`clang's argument "../b" names b, a tracked path its key doesn't hold (b/b.h isn't read)`,
		},
		{
			"a directory joined to -I",
			`exec.Command("clang", "-I../b", "x.c").Run() // LTool`,
			nil,
			`clang's argument "-I../b" names b, a tracked path its key doesn't hold (b/b.h isn't read)`,
		},
		{
			"a directory after =",
			`exec.Command("clang", "--include-directory=../b", "x.c").Run() // LTool`,
			nil,
			`names b, a tracked path its key doesn't hold (b/b.h isn't read)`,
		},
		{
			"a file",
			`exec.Command("clang", "-fsyntax-only", "../b/b.h").Run() // LTool`,
			nil,
			`clang's argument "../b/b.h" names b/b.h, a tracked path its key doesn't hold (b/b.h isn't read)`,
		},
		{
			"a directory the key reads",
			`exec.Command("clang", "-I", "../b", "x.c").Run() // LTool`,
			[]string{"b/b.h"},
			"",
		},
		{"no tracked path", `exec.Command("clang", "-I", "include", "-O2", "x.c").Run() // LTool`, nil, ""},
		{
			"git's own name for a revision",
			`exec.Command("git", "rev-parse", "@", "@{upstream}").Run() // LTool`,
			nil,
			"",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := floorTestSource(row.call)
			files := floorFiles(source, map[string]string{"b/b.h": "#define B 1\n"})
			verdict := floorJudge(test, files, floorUnit(nil, row.reads...))
			if row.why == "" {
				assertFloorWide(test, verdict, source)
			} else {
				assertFloorWide(test, verdict, source, floorWideWant{
					marker:   "LTool",
					call:     "exec.Command",
					whyParts: []string{row.why},
				})
			}
			assertFloorLists(test, verdict, 0, nil, nil)
		})
	}
}
