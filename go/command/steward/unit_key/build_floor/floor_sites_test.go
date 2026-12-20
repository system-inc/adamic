package build_floor

import (
	"strings"
	"testing"
)

// A product BuiltElsewhere names is the unit's only when its owner is the unit or a declared compiler: an owner in the
// closure isn't enough, since the owner's product test sits in its own _test.go, which no consumer's key names. The
// owner reads as "<package> <test>", as "<package>.<test>" and as an import path with the test glued on.
func TestAProductBuiltElsewhereIsTheUnitsOnlyWhenItsOwnerIsTheUnitOrADeclaredCompiler(test *testing.T) {
	test.Parallel()
	declared := []string{floorModule + "/b"}
	for _, row := range []struct {
		owner     string
		compilers []string
		wide      bool
	}{
		{owner: "b TestProduct_X", wide: true},
		{owner: "b.TestProduct_X", wide: true},
		{owner: floorModule + "/b.TestProduct_X", wide: true},
		{owner: "b TestProduct_X", compilers: declared},
		{owner: "b.TestProduct_X", compilers: declared},
		{owner: floorModule + "/b.TestProduct_X", compilers: declared},
		{owner: "a TestProduct_X"},
		{owner: "a.TestProduct_X"},
		{owner: floorModule + "/a.TestProduct_X"},
	} {
		test.Run(row.owner+" declaring "+strings.Join(row.compilers, ","), func(test *testing.T) {
			test.Parallel()
			source := floorTestSource(`build_cache.BuiltElsewhere(test, "x", nil, "` + row.owner + `", nil) // LOwner`)
			files := floorFiles(source, map[string]string{"b/b.go": "package b\n"})
			unit := floorUnit([]string{"b/b.go"})
			unit.Compilers = row.compilers
			verdict := floorJudge(test, files, unit)
			wants := []floorWideWant{}
			if row.wide {
				wants = append(wants, floorWideWant{
					marker: "LOwner",
					call:   "build_cache.BuiltElsewhere",
					whyParts: []string{
						"it reads a product " + strings.Fields(row.owner)[0] + " builds, which its key doesn't hold",
					},
				})
			}
			assertFloorWide(test, verdict, source, wants...)
			assertFloorLists(test, verdict, 0, nil, nil)
		})
	}
}

// A script a test runs from the tree is read: one that runs go keys wide, one that doesn't keeps the key, each is named
// in the verdict's reads, and a program named by an absolute path is a tool of the box's own that no file of the tree
// stands for (the tree holds a file under that spelling, which is not what runs). An interpreter run on code that runs
// go keys wide.
func TestAScriptThatRunsGoKeysWideAndOneThatDoesntIsRead(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name      string
		statement string
		files     map[string]string
		wide      []string
		read      []string
	}{
		{
			name:      "a script that runs go",
			statement: `exec.Command("./run.sh").Run() // LRun`,
			files:     map[string]string{"a/run.sh": "#!/bin/sh\ngo build ./...\n"},
			wide:      []string{"it runs the script a/run.sh, which runs go", "baseline doesn't hold"},
			read:      []string{"a/run.sh"},
		},
		{
			name:      "a script that doesn't run go",
			statement: `exec.Command("./run.sh").Run() // LRun`,
			files:     map[string]string{"a/run.sh": "#!/bin/sh\necho hi\n"},
			read:      []string{"a/run.sh"},
		},
		{
			name:      "a program named by an absolute path",
			statement: `exec.Command("/usr/bin/true").Run() // LRun`,
			files:     map[string]string{"a/usr/bin/true": "go build ./...\n"},
		},
		{
			name:      "an interpreter run on code that runs go",
			statement: `exec.Command("sh", "-c", "go build ./b").Run() // LRun`,
			wide:      []string{"it runs sh -c with code that runs go", "baseline doesn't hold"},
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := floorTestSource(row.statement)
			verdict := floorJudge(test, floorFiles(source, row.files), floorUnit(nil))
			wants := []floorWideWant{}
			if row.wide != nil {
				wants = append(wants, floorWideWant{marker: "LRun", call: "exec.Command", whyParts: row.wide})
			}
			assertFloorWide(test, verdict, source, wants...)
			assertFloorLists(test, verdict, 0, nil, row.read)
		})
	}
}

// An interpreter is judged by what it runs: the first argument past its flags is a script of the tree, read for go, and
// -c, -e and -p give code, which is read for go when it is a constant and keys wide when it isn't. A program that is no
// interpreter is a tool.
func TestAnInterpreterIsJudgedByTheCodeOrScriptItRuns(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name      string
		statement string
		files     map[string]string
		wide      []string
		read      []string
	}{
		{
			name:      "a script that runs go",
			statement: `exec.Command("sh", "check.sh").Run() // LRun`,
			files:     map[string]string{"a/check.sh": "go test ./b\n"},
			wide:      []string{"it runs the script a/check.sh, which runs go"},
			read:      []string{"a/check.sh"},
		},
		{
			name:      "a script that doesn't, past a flag",
			statement: `exec.Command("bash", "-x", "check.sh").Run() // LRun`,
			files:     map[string]string{"a/check.sh": "echo hi\n"},
			read:      []string{"a/check.sh"},
		},
		{
			name:      "a script it can't read",
			statement: `exec.Command("sh", os.Getenv("SCRIPT")).Run() // LRun`,
			wide:      []string{"it runs sh on unread (a function result)"},
		},
		{
			name:      "code it can't read",
			statement: `exec.Command("sh", "-c", os.Getenv("CODE")).Run() // LRun`,
			wide:      []string{"it runs sh -c with code it can't read"},
		},
		{
			name:      "code that runs nothing of go",
			statement: `exec.Command("sh", "-c", "echo hi").Run() // LRun`,
		},
		{
			name:      "a program that is no interpreter",
			statement: `exec.Command("make", "check").Run() // LRun`,
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := floorTestSource(row.statement)
			verdict := floorJudge(test, floorFiles(source, row.files), floorUnit(nil))
			wants := []floorWideWant{}
			if row.wide != nil {
				wants = append(wants, floorWideWant{marker: "LRun", call: "exec.Command", whyParts: row.wide})
			}
			assertFloorWide(test, verdict, source, wants...)
			assertFloorLists(test, verdict, 0, nil, row.read)
		})
	}
}

// A program a local holds once from toolchain.Path of a bare name is judged as the tool by that name, by the rules
// any named program is: go is still a go command judged by what it builds, an interpreter is still read for the script
// it runs, and any other name is a tool. A name with a slash could be a file of the tree, so it stays unread.
func TestAProgramToolchainPathResolvesIsJudgedAsTheToolItNames(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name       string
		statements []string
		files      map[string]string
		wide       []string
		read       []string
	}{
		{
			name: "go building a package its key doesn't hold",
			statements: []string{
				`goTool, _ := toolchain.Path("go")`,
				`exec.Command(goTool, "test", "-c", "../b").Run() // LRun`,
			},
			files: map[string]string{"b/b.go": "package b\n"},
			wide:  []string{"it builds b, a package's tests its key doesn't hold (b/b.go isn't read)"},
		},
		{
			name: "an interpreter on a script that runs go",
			statements: []string{
				`shell, _ := toolchain.Path("sh")`,
				`exec.Command(shell, "check.sh").Run() // LRun`,
			},
			files: map[string]string{"a/check.sh": "go test ./b\n"},
			wide:  []string{"it runs the script a/check.sh, which runs go"},
			read:  []string{"a/check.sh"},
		},
		{
			name: "a tool",
			statements: []string{
				`compiler, _ := toolchain.Path("clang")`,
				`exec.Command(compiler, "-c", "a.c").Run() // LRun`,
			},
		},
		{
			name: "a name with a slash",
			statements: []string{
				`compiler, _ := toolchain.Path("./bin/clang")`,
				`exec.Command(compiler, "-c", "a.c").Run() // LRun`,
			},
			wide: []string{"unread: the program is a function result", "baseline doesn't hold"},
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := floorSource([]string{"github.com/system-inc/adamic/go/compiler/toolchain"}, row.statements...)
			verdict := floorJudge(test, floorFiles(source, row.files), floorUnit(nil))
			wants := []floorWideWant{}
			if row.wide != nil {
				wants = append(wants, floorWideWant{marker: "LRun", call: "exec.Command", whyParts: row.wide})
			}
			assertFloorWide(test, verdict, source, wants...)
			assertFloorLists(test, verdict, 0, nil, row.read)
		})
	}
}

// A program whose path is a computed base joined with a constant tail runs a file of the tree when a tracked file ends
// in that tail, and the file is read for go; when none does, the path is a tool of the box's own and keys nothing.
func TestAScriptNamedByAComputedPathIsFoundByItsTail(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name  string
		files map[string]string
		wide  []string
		read  []string
	}{
		{
			name:  "a tracked file that runs go ends in the tail",
			files: map[string]string{"scripts/bin/tool.sh": "go build ./...\n"},
			wide:  []string{"it runs the script scripts/bin/tool.sh, which runs go"},
			read:  []string{"scripts/bin/tool.sh"},
		},
		{
			name:  "no tracked file ends in the tail",
			files: map[string]string{"scripts/bin/other.sh": "go build ./...\n"},
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := floorTestSource(`exec.Command(filepath.Join(os.Getenv("ROOT"), "bin", "tool.sh")).Run() // LRun`)
			verdict := floorJudge(test, floorFiles(source, row.files), floorUnit(nil))
			wants := []floorWideWant{}
			if row.wide != nil {
				wants = append(wants, floorWideWant{marker: "LRun", call: "exec.Command", whyParts: row.wide})
			}
			assertFloorWide(test, verdict, source, wants...)
			assertFloorLists(test, verdict, 0, nil, row.read)
		})
	}
}

// build_cache.GoTest is judged as a test build of the package it names, in the module it names: the root's, here. A
// package the key doesn't hold is wide, and the unit's own package is its own, a test file of it that the closure
// leaves out included.
func TestAGoTestSinkIsJudgedByThePackageItBuilds(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name   string
		target string
		wide   []string
	}{
		{
			name:   "a package the key doesn't hold",
			target: "./b",
			wide:   []string{"it builds b, a package's tests its key doesn't hold (b/b.go isn't read)"},
		},
		{name: "the unit's own package", target: "./a"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := floorTestSource(`build_cache.GoTest(test, "", "out", "` + row.target + `", nil) // LSink`)
			files := floorFiles(source, map[string]string{"b/b.go": "package b\n", "a/extra_test.go": "package a\n"})
			verdict := floorJudge(test, files, floorUnit(nil))
			wants := []floorWideWant{}
			if row.wide != nil {
				wants = append(wants, floorWideWant{marker: "LSink", call: "build_cache.GoTest", whyParts: row.wide})
			}
			assertFloorWide(test, verdict, source, wants...)
			assertFloorLists(test, verdict, 0, nil, nil)
		})
	}
}

// build_cache.Adamic builds ./go/command/adamic whatever its arguments, so it is covered only when the key reads every
// Go file of that directory and the packages those files import.
func TestAnAdamicSinkIsCoveredOnlyWhenItsDirectoryAndItsImportsAreRead(test *testing.T) {
	test.Parallel()
	source := floorTestSource(`build_cache.Adamic(test) // LAdamic`)
	for _, row := range []struct {
		name  string
		main  string
		reads []string
		wide  []string
	}{
		{
			name: "no file of its directory in the key",
			main: "package main\n\nimport \"fmt\"\n",
			wide: []string{
				"it builds go/command/adamic, a package its key doesn't hold (go/command/adamic/main.go isn't read)",
			},
		},
		{
			name:  "every file read and only the standard library imported",
			main:  "package main\n\nimport \"fmt\"\n",
			reads: []string{"go/command/adamic/main.go"},
		},
		{
			name:  "every file read and an import the key doesn't hold",
			main:  "package main\n\nimport \"" + floorModule + "/b\"\n",
			reads: []string{"go/command/adamic/main.go"},
			wide: []string{
				"it builds go/command/adamic, which imports " + floorModule + "/b: " +
					"it builds b, a package its key doesn't hold (b/b.go isn't read)",
			},
		},
		{
			name:  "every file read and its import read too",
			main:  "package main\n\nimport \"" + floorModule + "/b\"\n",
			reads: []string{"go/command/adamic/main.go", "b/b.go"},
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			files := floorFiles(source, map[string]string{
				"b/b.go":                    "package b\n",
				"go/command/adamic/main.go": row.main,
			})
			verdict := floorJudge(test, files, floorUnit(nil, row.reads...))
			wants := []floorWideWant{}
			if row.wide != nil {
				wants = append(wants, floorWideWant{marker: "LAdamic", call: "build_cache.Adamic", whyParts: row.wide})
			}
			assertFloorWide(test, verdict, source, wants...)
			assertFloorLists(test, verdict, 0, nil, nil)
		})
	}
}

// An -overlay or -modfile flag is reported with its value and whether the file it names sits in the unit's key, and the
// build it belongs to is judged as any build is: here each builds the unit's own package, so none is wide.
func TestAGoFlagThatReplacesWhatIsBuiltIsReportedWithWhetherItsFileIsInTheKey(test *testing.T) {
	test.Parallel()
	source := floorTestSource(
		`exec.Command("go", "build", "-overlay=./o.json", "./a").Run() // LOverlay`,
		`exec.Command("go", "build", "-modfile=./mod.json", "./a").Run() // LModfile`,
	)
	files := floorFiles(source, nil)
	overlay := func(inKey string) FlagReading {
		return FlagReading{
			Package: floorPackage,
			File:    "a/floor_test.go",
			Line:    floorMarkedLine(test, source, "LOverlay"),
			Flag:    "-overlay",
			Value:   `"./o.json"`,
			InKey:   inKey,
		}
	}
	modfile := func(inKey string) FlagReading {
		return FlagReading{
			Package: floorPackage,
			File:    "a/floor_test.go",
			Line:    floorMarkedLine(test, source, "LModfile"),
			Flag:    "-modfile",
			Value:   `"./mod.json"`,
			InKey:   inKey,
		}
	}
	for _, row := range []struct {
		name  string
		reads []string
		flags []FlagReading
	}{
		{name: "neither file read", flags: []FlagReading{overlay("no"), modfile("no")}},
		{name: "the overlay read", reads: []string{"o.json"}, flags: []FlagReading{overlay("yes"), modfile("no")}},
		{name: "the modfile read", reads: []string{"mod.json"}, flags: []FlagReading{overlay("no"), modfile("yes")}},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			verdict := floorJudge(test, files, floorUnit(nil, row.reads...))
			assertFloorWide(test, verdict, source)
			assertFloorLists(test, verdict, 0, row.flags, nil)
		})
	}
}

// A flag whose value is an absolute path or can't be read says so in place of yes or no, since the floor can't say
// whether the unit's key holds the file.
func TestAGoFlagWhoseFileCantBePlacedSaysSo(test *testing.T) {
	test.Parallel()
	source := floorTestSource(
		`exec.Command("go", "build", "-overlay=/etc/o.json", "./a").Run() // LAbsolute`,
		`exec.Command("go", "build", "-modfile="+os.Getenv("MODFILE"), "./a").Run() // LUnread`,
	)
	verdict := floorJudge(test, floorFiles(source, nil), floorUnit(nil))
	assertFloorWide(test, verdict, source)
	assertFloorLists(test, verdict, 0, []FlagReading{
		{
			Package: floorPackage,
			File:    "a/floor_test.go",
			Line:    floorMarkedLine(test, source, "LAbsolute"),
			Flag:    "-overlay",
			Value:   `"/etc/o.json"`,
			InKey:   "an absolute path",
		},
		{
			Package: floorPackage,
			File:    "a/floor_test.go",
			Line:    floorMarkedLine(test, source, "LUnread"),
			Flag:    "-modfile",
			Value:   "unread (a function result)",
			InKey:   "unread (a function result)",
		},
	}, nil)
}

// A build in another module is judged in that module: its import paths are the module's, a module with no go.mod in the
// checkout can't be built, a package of no module the checkout holds can't be placed, and a standard library package is
// the toolchain's, which the key holds.
func TestABuildInAnotherModuleIsJudgedInThatModule(test *testing.T) {
	test.Parallel()
	source := floorTestSource(
		`build_cache.GoBuildIn(test, "nested", "out", ".", nil) // LDot`,
		`build_cache.GoBuildIn(test, "nested", "out", "example.test/nested/sub", nil) // LImport`,
		`build_cache.GoBuildIn(test, "missing", "out", "./x", nil) // LNoModule`,
		`build_cache.GoBuildIn(test, "nested", "out", "example.test/other/x", nil) // LForeign`,
		`build_cache.GoBuildIn(test, "nested", "out", "fmt", nil) // LStandard`,
	)
	files := floorFiles(source, map[string]string{
		"nested/go.mod":   "module example.test/nested\n",
		"nested/n.go":     "package nested\n",
		"nested/sub/s.go": "package sub\n",
	})
	verdict := floorJudge(test, files, floorUnit([]string{"nested/n.go"}))
	assertFloorWide(test, verdict, source,
		floorWideWant{
			marker:   "LImport",
			call:     "build_cache.GoBuildIn",
			whyParts: []string{"it builds nested/sub, a package its key doesn't hold (nested/sub/s.go isn't read)"},
		},
		floorWideWant{
			marker:   "LNoModule",
			call:     "build_cache.GoBuildIn",
			whyParts: []string{`its module "missing" holds no go.mod in the checkout`},
		},
		floorWideWant{
			marker:   "LForeign",
			call:     "build_cache.GoBuildIn",
			whyParts: []string{`it builds "example.test/other/x", a package of no module the checkout holds`},
		},
	)
	assertFloorLists(test, verdict, 0, nil, nil)
}

// A package under a submodule the unit's key reads whole, a gitlink, is covered, and so is the submodule's own
// directory; a directory that only starts with the gitlink's name is not. Without the gitlink none of them is.
func TestAPackageUnderASubmoduleTheKeyReadsWholeIsCovered(test *testing.T) {
	test.Parallel()
	source := floorTestSource(
		`build_cache.GoBuild(test, "out", "./vendor/sub", nil) // LRoot`,
		`build_cache.GoBuild(test, "out", "./vendor/sub/pkg", nil) // LInside`,
		`build_cache.GoBuild(test, "out", "./vendor/sub/main.go", nil) // LFile`,
		`build_cache.GoBuild(test, "out", "./vendor/subtle", nil) // LSibling`,
	)
	files := floorFiles(source, map[string]string{
		"vendor/sub/main.go":      "package main\n\nimport \"fmt\"\n",
		"vendor/sub/pkg/p.go":     "package pkg\n",
		"vendor/subtle/p.go":      "package subtle\n",
		"vendor/subtle/p_test.go": "package subtle\n",
	})
	floor := New(floorCheckout(test, files), floorBaseline(test, `{}`))

	held := floorUnit(nil)
	held.Gitlinks = []string{"vendor/sub"}
	verdict := floor.Judge(held)
	assertFloorWide(test, verdict, source, floorWideWant{
		marker:   "LSibling",
		call:     "build_cache.GoBuild",
		whyParts: []string{"it builds vendor/subtle, a package its key doesn't hold (vendor/subtle/p.go isn't read)"},
	})
	assertFloorLists(test, verdict, 0, nil, nil)

	unheld := floor.Judge(floorUnit(nil))
	assertFloorWide(test, unheld, source,
		floorWideWant{
			marker:   "LRoot",
			call:     "build_cache.GoBuild",
			whyParts: []string{"it builds vendor/sub, a package its key doesn't hold (vendor/sub/main.go isn't read)"},
		},
		floorWideWant{
			marker: "LInside",
			call:   "build_cache.GoBuild",
			whyParts: []string{
				"it builds vendor/sub/pkg, a package its key doesn't hold (vendor/sub/pkg/p.go isn't read)",
			},
		},
		floorWideWant{
			marker:   "LFile",
			call:     "build_cache.GoBuild",
			whyParts: []string{"it builds vendor/sub/main.go, which its key doesn't read"},
		},
		floorWideWant{
			marker: "LSibling",
			call:   "build_cache.GoBuild",
			whyParts: []string{
				"it builds vendor/subtle, a package its key doesn't hold (vendor/subtle/p.go isn't read)",
			},
		},
	)
	assertFloorLists(test, unheld, 0, nil, nil)
}

// A build of a .go file is covered when the key reads the file and the packages it imports, and wide when it doesn't
// read the file, when an import isn't held, or when the file's imports can't be read.
func TestAGoFileTargetIsCoveredWhenTheKeyReadsItAndItsImports(test *testing.T) {
	test.Parallel()
	source := floorTestSource(
		`build_cache.GoBuild(test, "out", "./tool/main.go", nil) // LUnread`,
		`build_cache.GoBuild(test, "out", "./a/main.go", nil) // LRead`,
		`build_cache.GoBuild(test, "out", "./c/main.go", nil) // LImports`,
		`build_cache.GoBuild(test, "out", "./d/main.go", nil) // LBroken`,
	)
	files := floorFiles(source, map[string]string{
		"tool/main.go": "package main\n",
		"a/main.go":    "package main\n\nimport \"fmt\"\n",
		"b/b.go":       "package b\n",
		"c/main.go":    "package main\n\nimport \"" + floorModule + "/b\"\n",
		"d/main.go":    "package\n",
	})
	verdict := floorJudge(test, files, floorUnit(nil, "a/main.go", "c/main.go", "d/main.go"))
	assertFloorWide(test, verdict, source,
		floorWideWant{
			marker:   "LUnread",
			call:     "build_cache.GoBuild",
			whyParts: []string{"it builds tool/main.go, which its key doesn't read"},
		},
		floorWideWant{
			marker: "LImports",
			call:   "build_cache.GoBuild",
			whyParts: []string{
				"it builds c/main.go, which imports " + floorModule + "/b: " +
					"it builds b, a package its key doesn't hold (b/b.go isn't read)",
			},
		},
		floorWideWant{
			marker:   "LBroken",
			call:     "build_cache.GoBuild",
			whyParts: []string{"it builds d/main.go, whose imports can't be read"},
		},
	)
	assertFloorLists(test, verdict, 0, nil, nil)
}

// A -toolexec or -exec program runs under the build, so it is judged like any program the unit runs: a script of the
// tree that runs go keys wide and is read, a tool of the box's own keys nothing, and one the walker can't read keys
// wide.
func TestAToolexecProgramIsJudgedLikeAnyProgramTheUnitRuns(test *testing.T) {
	test.Parallel()
	source := floorTestSource(
		`exec.Command("go", "build", "-toolexec=./wrap.sh", "./a").Run() // LScript`,
		`exec.Command("go", "build", "-toolexec", os.Getenv("WRAPPER"), "./a").Run() // LUnread`,
		`exec.Command("go", "build", "-toolexec=/usr/bin/time", "./a").Run() // LTool`,
	)
	files := floorFiles(source, map[string]string{"a/wrap.sh": "#!/bin/sh\nexec go tool compile \"$@\"\n"})
	verdict := floorJudge(test, files, floorUnit(nil))
	assertFloorWide(test, verdict, source,
		floorWideWant{
			marker:   "LScript",
			call:     "exec.Command",
			whyParts: []string{"-toolexec it runs the script a/wrap.sh, which runs go"},
		},
		floorWideWant{
			marker:   "LUnread",
			call:     "exec.Command",
			whyParts: []string{"unread: -toolexec's value isn't a constant", "baseline doesn't hold"},
		},
	)
	assertFloorLists(test, verdict, 0, nil, []string{"a/wrap.sh"})
}
