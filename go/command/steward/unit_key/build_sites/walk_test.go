package build_sites

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// The build-site walker's tests (#bgy89ez). Each fixture package is inline: parsed, never compiled, so a fixture can
// call what it likes. Each test asserts every site's whole reading (assertBuildSites), never a count alone.

// buildSiteFixtureImports is the import block every fixture file opens with.
const buildSiteFixtureImports = `import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)
`

// walkBuildSiteFixture walks one fixture package of one file, fixture.go, under example.com/fixture.
func walkBuildSiteFixture(test *testing.T, source string, imported map[string]*Reading) *Reading {
	test.Helper()
	reading, walkPackageError := Walk(
		"example.com/fixture",
		map[string][]byte{"fixture.go": []byte(source)},
		imported,
	)
	if walkPackageError != nil {
		test.Fatal(walkPackageError)
	}
	return reading
}

// buildSiteLine is the line of source a marker comment sits on: each fixture marks its calls "// L<name>".
func buildSiteLine(test *testing.T, source, marker string) int {
	test.Helper()
	for index, line := range strings.Split(source, "\n") {
		if strings.HasSuffix(line, "// "+marker) {
			return index + 1
		}
	}
	test.Fatalf("no line marked %s", marker)
	return 0
}

// knownSite, tailSite and unreadSite are siteValues as the walker reads them.
func knownSite(text string) Value { return Value{Text: text, Known: true} }

func tailSite(text string) Value { return Value{Text: text, Tail: true} }

func unreadSite(why string) Value { return Value{Why: why} }

func knownSites(texts ...string) []Value {
	values := []Value{}
	for _, text := range texts {
		values = append(values, knownSite(text))
	}
	return values
}

// assertBuildSites compares every field of every site, so a site read right in one role and wrong in another can't
// pass. An empty slice and a nil one are the same reading.
func assertBuildSites(test *testing.T, got, want []Site) {
	test.Helper()
	if len(got) != len(want) {
		test.Errorf("%d sites, want %d", len(got), len(want))
	}
	for index := 0; index < max(len(got), len(want)); index++ {
		if index >= len(got) {
			test.Errorf("site %d missing, want %+v", index, want[index])
			continue
		}
		if index >= len(want) {
			test.Errorf("site %d unwanted: %+v", index, got[index])
			continue
		}
		// A call's hash is held apart (TestABuildSitesCallHashMovesWithItsCallAlone): here it need only be one.
		if len(got[index].CallHash) != 64 {
			test.Errorf(
				"site %d (%s:%d) has no call hash: %q",
				index, got[index].File, got[index].Line, got[index].CallHash,
			)
		}
		got[index].CallHash, want[index].CallHash = "", ""
		gotValue := reflect.ValueOf(normalizedSite(got[index]))
		wantValue := reflect.ValueOf(normalizedSite(want[index]))
		for field := 0; field < gotValue.NumField(); field++ {
			if !reflect.DeepEqual(gotValue.Field(field).Interface(), wantValue.Field(field).Interface()) {
				test.Errorf(
					"site %d (%s:%d %s) %s = %+v, want %+v",
					index, got[index].File, got[index].Line, got[index].Call,
					gotValue.Type().Field(field).Name,
					gotValue.Field(field).Interface(),
					wantValue.Field(field).Interface(),
				)
			}
		}
	}
}

func normalizedSite(site Site) Site {
	if len(site.Targets) == 0 {
		site.Targets = nil
	}
	if len(site.Arguments) == 0 {
		site.Arguments = nil
	}
	if len(site.Flags) == 0 {
		site.Flags = nil
	}
	if len(site.Through) == 0 {
		site.Through = nil
	}
	return site
}

// Every sink row, its roles constants, reads as its kind: GoTest with "cohere" and "./internal/gitignore" builds the
// cohere module's package with its tests, and GoBuildIn's and GoInputs' space-separated packages split.
func TestBuildSiteEverySinkReadsItsRoles(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func sinks(t *testing.T, ctx context.Context) {
	build_cache.GoBuild(t, "json-types", "./oracle/json_types.go", nil) // LGoBuild
	build_cache.GoTest(t, "cohere", "oracle", "./internal/gitignore", nil) // LGoTest
	build_cache.GoBuildIn(t, "cohere", "printer", "./cmd/a/main.go ./cmd/a/side.go", nil) // LGoBuildIn
	build_cache.GoTestMutated(t, "cohere", "mutant", "./internal/x", nil, nil) // LGoTestMutated
	build_cache.GoBuildInMutated(t, "cohere", "mutant", "./cmd/y", nil, nil) // LGoBuildInMutated
	build_cache.GoBuildInInputs("cohere", "key", "./cmd/z", nil, nil) // LGoBuildInInputs
	build_cache.GoInputs("main.c", "./internal/load ./internal/lower", nil, nil) // LGoInputs
	build_cache.GoTestInputs("", "oracle.test", "./internal/oracle", nil, nil) // LGoTestInputs
	build_cache.Adamic(t) // LAdamic
	build_cache.AdamicBuiltElsewhere(t) // LAdamicBuiltElsewhere
	build_cache.GoExports(t, "./internal/ir", "./internal/flow") // LGoExports
	build_cache.GoDirectExports(t, "./internal/ir") // LGoDirectExports
	toolchain.Command("node", "script.mjs") // LCommand
	toolchain.CommandIn("cohere", "go", "vet", "./...") // LCommandIn
	toolchain.CommandContextIn(ctx, "", "node", "--version") // LCommandContextIn
	exec.Command("python3", "hook.py") // LExecCommand
	exec.CommandContext(ctx, "go", "list", "-test", "-json", "./internal/ir") // LExecCommandContext
	toolchain.GitCommand("status")
	toolchain.GitCommandIn("cohere", "status")
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	line := func(marker string) int { return buildSiteLine(test, source, marker) }
	root := knownSite("")
	build := func(marker, call string, compilesTests bool, module Value, targets ...string) Site {
		return Site{
			File:     "fixture.go",
			Line:     line(marker),
			Function: "sinks",
			Call:     call,
			Kind:     "Build",
			Test:     compilesTests,
			Module:   module,
			Targets:  knownSites(targets...),
		}
	}
	exports := build("LGoExports", "build_cache.GoExports", true, root, "./internal/ir", "./internal/flow")
	exports.Kind = "Exports"
	directExports := build("LGoDirectExports", "build_cache.GoDirectExports", true, root, "./internal/ir")
	directExports.Kind = "Exports"
	execSite := func(marker, call string, program string, arguments ...string) Site {
		return Site{
			File:      "fixture.go",
			Line:      line(marker),
			Function:  "sinks",
			Call:      call,
			Kind:      "Exec",
			Program:   knownSite(program),
			Directory: knownSite(""),
			Arguments: knownSites(arguments...),
		}
	}
	vet := execSite("LCommandIn", "toolchain.CommandIn", "go", "vet", "./...")
	vet.Go, vet.Test, vet.Targets, vet.Directory = true, true, knownSites("./..."), knownSite("cohere")
	list := execSite("LExecCommandContext", "exec.CommandContext", "go", "list", "-test", "-json", "./internal/ir")
	list.Go, list.Test, list.Targets = true, true, knownSites("./internal/ir")
	assertBuildSites(test, reading.Sites, []Site{
		build("LGoBuild", "build_cache.GoBuild", false, root, "./oracle/json_types.go"),
		build("LGoTest", "build_cache.GoTest", true, knownSite("cohere"), "./internal/gitignore"),
		build("LGoBuildIn", "build_cache.GoBuildIn", false, knownSite("cohere"), "./cmd/a/main.go", "./cmd/a/side.go"),
		build("LGoTestMutated", "build_cache.GoTestMutated", true, knownSite("cohere"), "./internal/x"),
		build("LGoBuildInMutated", "build_cache.GoBuildInMutated", false, knownSite("cohere"), "./cmd/y"),
		build("LGoBuildInInputs", "build_cache.GoBuildInInputs", false, knownSite("cohere"), "./cmd/z"),
		build("LGoInputs", "build_cache.GoInputs", false, root, "./internal/load", "./internal/lower"),
		build("LGoTestInputs", "build_cache.GoTestInputs", true, root, "./internal/oracle"),
		build("LAdamic", "build_cache.Adamic", false, root, "./go/command/adamic"),
		build("LAdamicBuiltElsewhere", "build_cache.AdamicBuiltElsewhere", false, root, "./go/command/adamic"),
		exports,
		directExports,
		execSite("LCommand", "toolchain.Command", "node", "script.mjs"),
		vet,
		execSite("LCommandContextIn", "toolchain.CommandContextIn", "node", "--version"),
		execSite("LExecCommand", "exec.Command", "python3", "hook.py"),
		list,
	})
}

// BuiltElsewhere's owner reads Known, its inputs argument's call is a site of its own, and its result is a built
// path, so the function returning it is Built.
func TestBuildSiteBuiltElsewhereReadsItsOwnerAndItsInputsCall(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func fixtures(t *testing.T) string {
	directory := build_cache.BuiltElsewhere(t, "registry", build_cache.GoTestInputs("", "oracle.test", "./internal/oracle", nil, nil), // LOwner
		"internal/oracle TestProduct_OracleCompilingFixtures", func(string) error {
			return nil
		})
	return filepath.Join(directory, "fixtures.json")
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	line := buildSiteLine(test, source, "LOwner")
	assertBuildSites(test, reading.Sites, []Site{
		{
			File:     "fixture.go",
			Line:     line,
			Function: "fixtures",
			Call:     "build_cache.BuiltElsewhere",
			Kind:     "Owner",
			Owner:    knownSite("internal/oracle TestProduct_OracleCompilingFixtures"),
		},
		{
			File:     "fixture.go",
			Line:     line,
			Function: "fixtures",
			Call:     "build_cache.GoTestInputs",
			Kind:     "Build",
			Test:     true,
			Module:   knownSite(""),
			Targets:  knownSites("./internal/oracle"),
		},
	})
	if !reading.Built["fixtures"] {
		test.Errorf("fixtures returns a join beneath BuiltElsewhere's directory, and isn't Built: %v", reading.Built)
	}
}

// go test -c -o <out> ./internal/oracle builds ./internal/oracle with its tests: -o's value, which the walker can't
// read as a constant, is a flag's value and never a target, and leaves the site read.
func TestBuildSiteGoTestExecReadsItsTargetPastOutput(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func oracle(t *testing.T) {
	out := filepath.Join(t.TempDir(), "oracle.test")
	exec.Command("go", "test", "-c", "-o", out, "./internal/oracle") // LExec
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	assertBuildSites(test, reading.Sites, []Site{{
		File:      "fixture.go",
		Line:      buildSiteLine(test, source, "LExec"),
		Function:  "oracle",
		Call:      "exec.Command",
		Kind:      "Exec",
		Test:      true,
		Program:   knownSite("go"),
		Directory: knownSite(""),
		Go:        true,
		Targets:   knownSites("./internal/oracle"),
		Arguments: []Value{
			knownSite("test"),
			knownSite("-c"),
			knownSite("-o"),
			tailSite("oracle.test"),
			knownSite("./internal/oracle"),
		},
	}})
}

// A program that is GoBuild's result is Built: the binary the build site beside it builds.
func TestBuildSiteExecOfABuiltBinaryIsBuilt(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func tool(t *testing.T) {
	bin := build_cache.GoBuild(t, "tool", "./cmd/tool", nil) // LBuild
	exec.Command(bin, "-test.run=X") // LExec
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	assertBuildSites(test, reading.Sites, []Site{
		{
			File:     "fixture.go",
			Line:     buildSiteLine(test, source, "LBuild"),
			Function: "tool",
			Call:     "build_cache.GoBuild",
			Kind:     "Build",
			Module:   knownSite(""),
			Targets:  knownSites("./cmd/tool"),
		},
		{
			File:      "fixture.go",
			Line:      buildSiteLine(test, source, "LExec"),
			Function:  "tool",
			Call:      "exec.Command",
			Kind:      "Exec",
			Program:   Value{Built: true},
			Directory: knownSite(""),
			Arguments: knownSites("-test.run=X"),
		},
	})
}

// A function whose variadic parameter is an exec's arguments whole is a wrapper: its own exec isn't a site, and each
// call to it is, read at the call, with the wrapper call in Through.
func TestBuildSiteWrapperCallIsTheSite(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func toolchainGo(args ...string) {
	exec.Command("go", args...) // LSink
}

func build() {
	toolchainGo("build", "./x") // LCall
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	call := buildSiteLine(test, source, "LCall")
	assertBuildSites(test, reading.Sites, []Site{{
		File:      "fixture.go",
		Line:      call,
		Function:  "build",
		Call:      "example.com/fixture.toolchainGo",
		Kind:      "Exec",
		Program:   knownSite("go"),
		Directory: knownSite(""),
		Go:        true,
		Arguments: knownSites("build", "./x"),
		Targets:   knownSites("./x"),
		Through:   []string{"fixture.go:" + strconv.Itoa(call) + " example.com/fixture.toolchainGo"},
	}})
	wrapper, found := reading.Wrappers["toolchainGo"]
	if !found || !reflect.DeepEqual(wrapper.Parameters, map[string]int{"Arguments": 0}) {
		test.Fatalf("toolchainGo's wrapper = %+v, %v; want its arguments fed by parameter 0", wrapper, found)
	}
	assertBuildSites(test, []Site{wrapper.Site}, []Site{{
		File:      "fixture.go",
		Line:      buildSiteLine(test, source, "LSink"),
		Function:  "toolchainGo",
		Call:      "exec.Command",
		Kind:      "Exec",
		Program:   knownSite("go"),
		Directory: knownSite(""),
	}})
}

// A wrapper in one package is a site at its call in another that holds its reading.
func TestBuildSiteWrapperAcrossPackages(test *testing.T) {
	test.Parallel()
	sourceA := "package a\n\nimport \"os/exec\"\n\n" + `// Run runs name.
func Run(name string, args ...string) error {
	return exec.Command(name, args...).Run()
}
`
	libraryReading, walkPackageError := Walk("example.com/a", map[string][]byte{"a.go": []byte(sourceA)}, nil)
	if walkPackageError != nil {
		test.Fatal(walkPackageError)
	}
	assertBuildSites(test, libraryReading.Sites, nil)
	if !reflect.DeepEqual(libraryReading.Wrappers["Run"].Parameters, map[string]int{"Program": 0, "Arguments": 1}) {
		test.Fatalf(
			"Run's wrapper = %+v, want its program and arguments fed by parameters 0 and 1",
			libraryReading.Wrappers["Run"],
		)
	}
	sourceB := "package b\n\nimport \"example.com/a\"\n\n" + `func check() error {
	return a.Run("go", "vet", "./y") // LCall
}
`
	callerReading, walkPackageError := Walk(
		"example.com/b",
		map[string][]byte{"b.go": []byte(sourceB)},
		map[string]*Reading{"example.com/a": libraryReading},
	)
	if walkPackageError != nil {
		test.Fatal(walkPackageError)
	}
	call := buildSiteLine(test, sourceB, "LCall")
	assertBuildSites(test, callerReading.Sites, []Site{{
		File:      "b.go",
		Line:      call,
		Function:  "check",
		Call:      "example.com/a.Run",
		Kind:      "Exec",
		Test:      true,
		Program:   knownSite("go"),
		Directory: knownSite(""),
		Go:        true,
		Arguments: knownSites("vet", "./y"),
		Targets:   knownSites("./y"),
		Through:   []string{"b.go:" + strconv.Itoa(call) + " example.com/a.Run"},
	}})
}

// A wrapper calling a wrapper with its own parameter is a wrapper too, to a fixpoint: the site is at the outermost
// call, and Through names each wrapper call, outermost first.
func TestBuildSiteWrapperChainWithinAPackage(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func use() {
	outer("test", "-c", "./z") // LUse
}

func outer(args ...string) error {
	return inner("go", args...) // LOuter
}

func inner(name string, args ...string) error {
	return toolchain.Command(name, args...).Run()
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	use, outer := buildSiteLine(test, source, "LUse"), buildSiteLine(test, source, "LOuter")
	assertBuildSites(test, reading.Sites, []Site{{
		File:      "fixture.go",
		Line:      use,
		Function:  "use",
		Call:      "example.com/fixture.outer",
		Kind:      "Exec",
		Test:      true,
		Program:   knownSite("go"),
		Directory: knownSite(""),
		Go:        true,
		Arguments: knownSites("test", "-c", "./z"),
		Targets:   knownSites("./z"),
		Through: []string{
			"fixture.go:" + strconv.Itoa(use) + " example.com/fixture.outer",
			"fixture.go:" + strconv.Itoa(outer) + " example.com/fixture.inner",
		},
	}})
	if !reflect.DeepEqual(reading.Wrappers["outer"].Parameters, map[string]int{"Arguments": 0}) ||
		!reflect.DeepEqual(reading.Wrappers["inner"].Parameters, map[string]int{"Program": 0, "Arguments": 1}) {
		test.Errorf("wrappers = %+v", reading.Wrappers)
	}
}

// A role the walker can't read is Unknown, with why, so the keying side keys wide: never dropped, never guessed.
func TestBuildSiteUnknownsSayWhy(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name, body string
		want       func(line int) Site
	}{
		{"a struct field as the program", `type runner struct{ tool string }

func run(r runner) {
	exec.Command(r.tool, "x") // LSite
}
`, func(line int) Site {
			return Site{
				File:      "fixture.go",
				Line:      line,
				Function:  "run",
				Call:      "exec.Command",
				Kind:      "Exec",
				Program:   unreadSite("a struct field"),
				Directory: knownSite(""),
				Arguments: knownSites("x"),
				Unknown:   "the program is a struct field",
			}
		}},
		{"a target partly a parameter", `func build(t *testing.T, pkg string) string {
	return build_cache.GoBuild(t, "x", "./"+pkg, nil) // LSite
}
`, func(line int) Site {
			return Site{
				File:     "fixture.go",
				Line:     line,
				Function: "build",
				Call:     "build_cache.GoBuild",
				Kind:     "Build",
				Module:   knownSite(""),
				Targets:  []Value{unreadSite("partly a parameter")},
				Unknown:  "a target is partly a parameter",
			}
		}},
		{"a method's parameter", `type runner struct{}

func (r *runner) run(name string) {
	exec.Command(name) // LSite
}
`, func(line int) Site {
			return Site{
				File:      "fixture.go",
				Line:      line,
				Function:  "runner.run",
				Call:      "exec.Command",
				Kind:      "Exec",
				Program:   unreadSite("a method's parameter"),
				Directory: knownSite(""),
				Unknown:   "the program is a method's parameter",
			}
		}},
		{"a variable assigned twice", `func build(t *testing.T, wide bool) {
	pkg := "./a"
	if wide {
		pkg = "./b"
	}
	build_cache.GoBuild(t, "x", pkg, nil) // LSite
}
`, func(line int) Site {
			return Site{
				File:     "fixture.go",
				Line:     line,
				Function: "build",
				Call:     "build_cache.GoBuild",
				Kind:     "Build",
				Module:   knownSite(""),
				Targets:  []Value{unreadSite("a variable assigned twice")},
				Unknown:  "a target is a variable assigned twice",
			}
		}},
		{"an arguments slice it can't read", `func build(t *testing.T) {
	build_cache.GoTest(t, "", "x", "./a", flags()) // LSite
}
`, func(line int) Site {
			return Site{
				File:     "fixture.go",
				Line:     line,
				Function: "build",
				Call:     "build_cache.GoTest",
				Kind:     "Build",
				Test:     true,
				Module:   knownSite(""),
				Targets:  knownSites("./a"),
				Unknown:  "the build's arguments aren't a list it reads",
			}
		}},
		{"a -toolexec it can't read", `func build() {
	exec.Command("go", "build", "-toolexec", tool(), "./a") // LSite
}
`, func(line int) Site {
			return Site{
				File:      "fixture.go",
				Line:      line,
				Function:  "build",
				Call:      "exec.Command",
				Kind:      "Exec",
				Program:   knownSite("go"),
				Directory: knownSite(""),
				Go:        true,
				Arguments: []Value{
					knownSite("build"),
					knownSite("-toolexec"),
					unreadSite("a function result"),
					knownSite("./a"),
				},
				Targets: knownSites("./a"),
				Flags:   []Flag{{Name: "-toolexec", Value: unreadSite("a function result")}},
				Unknown: "-toolexec's value isn't a constant",
			}
		}},
	}
	for _, held := range cases {
		test.Run(held.name, func(subtest *testing.T) {
			subtest.Parallel()
			source := "package fixture\n\n" + buildSiteFixtureImports + "\n" + held.body
			reading := walkBuildSiteFixture(subtest, source, nil)
			assertBuildSites(subtest, reading.Sites, []Site{held.want(buildSiteLine(subtest, source, "LSite"))})
			if len(reading.Wrappers) != 0 {
				subtest.Errorf("a site it can't read made a wrapper: %+v", reading.Wrappers)
			}
		})
	}
}

// A flag written "-overlay=" + a value it can't read is the flag, with that value said, and the site is read; a
// constant -modfile is Known.
func TestBuildSiteFlagsInABuildsArguments(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func oracle(t *testing.T) {
	overlay := writeOverlay(t)
	build_cache.GoTest(t, "cohere", "oracle", "./internal/gitignore", []string{"-overlay=" + overlay}) // LOverlay
	build_cache.GoBuild(t, "x", "./cmd/x", []string{"-modfile=x.mod", "-trimpath"}) // LModfile
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	assertBuildSites(test, reading.Sites, []Site{
		{
			File:     "fixture.go",
			Line:     buildSiteLine(test, source, "LOverlay"),
			Function: "oracle",
			Call:     "build_cache.GoTest",
			Kind:     "Build",
			Test:     true,
			Module:   knownSite("cohere"),
			Targets:  knownSites("./internal/gitignore"),
			Flags:    []Flag{{Name: "-overlay", Value: unreadSite("a function result")}},
		},
		{
			File:     "fixture.go",
			Line:     buildSiteLine(test, source, "LModfile"),
			Function: "oracle",
			Call:     "build_cache.GoBuild",
			Kind:     "Build",
			Module:   knownSite(""),
			Targets:  knownSites("./cmd/x"),
			Flags:    []Flag{{Name: "-modfile", Value: knownSite("x.mod")}},
		},
	})
}

// A join whose base isn't constant reads its constant tail: a script's path beneath a root, and a go beneath a
// toolchain's directory, which is go.
func TestBuildSiteJoinTail(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func run(t *testing.T) {
	root := repositoryRoot()
	exec.Command("node", filepath.Join(root, "oracle", "node.mjs")) // LNode
	exec.Command(filepath.Join(os.Getenv("GOROOT"), "bin", "go"), "build", "./x") // LGo
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	assertBuildSites(test, reading.Sites, []Site{
		{
			File:      "fixture.go",
			Line:      buildSiteLine(test, source, "LNode"),
			Function:  "run",
			Call:      "exec.Command",
			Kind:      "Exec",
			Program:   knownSite("node"),
			Directory: knownSite(""),
			Arguments: []Value{tailSite("oracle/node.mjs")},
		},
		{
			File:      "fixture.go",
			Line:      buildSiteLine(test, source, "LGo"),
			Function:  "run",
			Call:      "exec.Command",
			Kind:      "Exec",
			Program:   tailSite("bin/go"),
			Directory: knownSite(""),
			Go:        true,
			Arguments: knownSites("build", "./x"),
			Targets:   knownSites("./x"),
		},
	})
}

// Each named function's hash is its own bytes: an edit to one function's body moves its hash and no other's, and an
// edit to a doc comment moves none.
func TestBuildSiteFunctionHashesMoveOnlyWithTheirOwnBody(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
// first is one.
func first() string { return "one" }

type box struct{}

// open opens.
func (b *box) open() string { return "open" }

func last() string { return "last" }
`
	before := walkBuildSiteFixture(test, source, nil)
	if len(before.Functions) != 3 || before.Functions["first"] == "" || before.Functions["box.open"] == "" ||
		before.Functions["last"] == "" {
		test.Fatalf("functions = %v, want first, box.open and last", before.Functions)
	}
	edited := walkBuildSiteFixture(test, strings.Replace(source, `return "open"`, `return "opened"`, 1), nil)
	for name, hash := range before.Functions {
		if moved := edited.Functions[name] != hash; moved != (name == "box.open") {
			test.Errorf("%s's hash moved %v after an edit to box.open's body", name, moved)
		}
	}
	documented := walkBuildSiteFixture(
		test,
		strings.Replace(source, "// first is one.", "// first is the first.", 1),
		nil,
	)
	if !reflect.DeepEqual(documented.Functions, before.Functions) {
		test.Errorf("a doc comment's edit moved a hash: %v, was %v", documented.Functions, before.Functions)
	}
}

// goExecSite is a go exec's site as the directory tests read it: go build, or vet, of one package, in a directory.
func goExecSite(line int, function, call, verb, target string, directory Value, unknown string) Site {
	return Site{
		File:      "fixture.go",
		Line:      line,
		Function:  function,
		Call:      call,
		Kind:      "Exec",
		Test:      verb == "vet",
		Program:   knownSite("go"),
		Directory: directory,
		Go:        true,
		Arguments: knownSites(verb, target),
		Targets:   knownSites(target),
		Unknown:   unknown,
	}
}

// CommandIn's and CommandContextIn's directory is their argument: a go exec in a directory the walker can't read is
// Unknown, since go places its targets and its go.mod by it.
func TestBuildSiteDirectoryOfCommandInIsItsArgument(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func build(ctx context.Context) {
	toolchain.CommandIn("cohere", "go", "build", "./x") // LIn
	root := repositoryRoot()
	toolchain.CommandContextIn(ctx, root, "go", "vet", "./y") // LContext
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	assertBuildSites(test, reading.Sites, []Site{
		goExecSite(
			buildSiteLine(test, source, "LIn"),
			"build", "toolchain.CommandIn", "build", "./x", knownSite("cohere"), "",
		),
		goExecSite(
			buildSiteLine(test, source, "LContext"),
			"build", "toolchain.CommandContextIn", "vet", "./y",
			unreadSite("a function result"), "the directory isn't read: a function result",
		),
	})
}

// A command held in a local and given one Dir runs there.
func TestBuildSiteDirectoryOfOneDirectoryAssignment(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func build() error {
	command := exec.Command("go", "build", "./x") // LSite
	command.Dir = "cohere"
	return command.Run()
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	assertBuildSites(test, reading.Sites, []Site{
		goExecSite(
			buildSiteLine(test, source, "LSite"),
			"build", "exec.Command", "build", "./x", knownSite("cohere"), "",
		),
	})
}

// A command held in a local and given no Dir runs in the test's own directory, and passing it on after it ran
// doesn't move that.
func TestBuildSiteDirectoryOfNoDirectoryAssignment(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func build(t *testing.T) {
	command := exec.Command("go", "build", "./x") // LSite
	output, err := command.CombinedOutput()
	t.Log(command, output, err)
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	assertBuildSites(test, reading.Sites, []Site{
		goExecSite(buildSiteLine(test, source, "LSite"), "build", "exec.Command", "build", "./x", knownSite(""), ""),
	})
}

// A command given Dir twice can't be read: which one stands at its run is flow the walker doesn't follow.
func TestBuildSiteDirectoryOfDirectoryAssignedTwice(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func build(wide bool) error {
	command := exec.Command("go", "build", "./x") // LSite
	command.Dir = "a"
	if wide {
		command.Dir = "b"
	}
	return command.Run()
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	assertBuildSites(test, reading.Sites, []Site{
		goExecSite(
			buildSiteLine(test, source, "LSite"),
			"build", "exec.Command", "build", "./x",
			unreadSite("Dir assigned twice"), "the directory isn't read: Dir assigned twice",
		),
	})
}

// A command passed to a function before it runs leaves the function, which can give it a Dir the walker never sees.
func TestBuildSiteDirectoryOfACommandPassedOn(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func build() error {
	command := toolchain.Command("go", "build", "./x") // LSite
	prepare(command)
	return command.Run()
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	assertBuildSites(test, reading.Sites, []Site{
		goExecSite(
			buildSiteLine(test, source, "LSite"),
			"build", "toolchain.Command", "build", "./x",
			unreadSite("the command leaves the function"), "the directory isn't read: the command leaves the function",
		),
	})
}

// A command returned, held in a local or as the call itself, leaves the function too. Not go, it's said as read.
func TestBuildSiteDirectoryOfACommandReturned(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func node() *exec.Cmd {
	command := exec.Command("node", "x.mjs") // LHeld
	return command
}

func python() *exec.Cmd {
	return exec.Command("python3", "y.py") // LCall
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	leaves := unreadSite("the command leaves the function")
	assertBuildSites(test, reading.Sites, []Site{
		{
			File:      "fixture.go",
			Line:      buildSiteLine(test, source, "LHeld"),
			Function:  "node",
			Call:      "exec.Command",
			Kind:      "Exec",
			Program:   knownSite("node"),
			Directory: leaves,
			Arguments: knownSites("x.mjs"),
		},
		{
			File:      "fixture.go",
			Line:      buildSiteLine(test, source, "LCall"),
			Function:  "python",
			Call:      "exec.Command",
			Kind:      "Exec",
			Program:   knownSite("python3"),
			Directory: leaves,
			Arguments: knownSites("y.py"),
		},
	})
}

// A command run where it's made, its run chained to the call, runs in the test's own directory.
func TestBuildSiteDirectoryOfAChainedCommand(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func build(ctx context.Context) ([]byte, error) {
	return exec.CommandContext(ctx, "go", "vet", "./y").Output() // LSite
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	assertBuildSites(test, reading.Sites, []Site{
		goExecSite(
			buildSiteLine(test, source, "LSite"),
			"build", "exec.CommandContext", "vet", "./y", knownSite(""), "",
		),
	})
}

// A command's Dir fed by its function's parameter is a wrapper's role: read at each call.
func TestBuildSiteDirectoryOfAWrappersParameter(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func goIn(directory string, args ...string) error {
	command := exec.Command("go", args...)
	command.Dir = directory
	return command.Run()
}

func build() error {
	return goIn("cohere", "build", "./x") // LCall
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	call := buildSiteLine(test, source, "LCall")
	want := goExecSite(call, "build", "example.com/fixture.goIn", "build", "./x", knownSite("cohere"), "")
	want.Through = []string{"fixture.go:" + strconv.Itoa(call) + " example.com/fixture.goIn"}
	assertBuildSites(test, reading.Sites, []Site{want})
	if !reflect.DeepEqual(reading.Wrappers["goIn"].Parameters, map[string]int{"Directory": 0, "Arguments": 1}) {
		test.Errorf(
			"goIn's wrapper = %+v, want its directory and arguments fed by parameters 0 and 1",
			reading.Wrappers["goIn"],
		)
	}
}

// A file that doesn't parse is an error naming it.
func TestBuildSiteWalkOfAFileThatDoesntParseNamesIt(test *testing.T) {
	test.Parallel()
	_, walkPackageError := Walk(
		"example.com/fixture",
		map[string][]byte{
			"good.go":   []byte("package fixture\n"),
			"broken.go": []byte("package fixture\n\nfunc {\n"),
		},
		nil,
	)
	if walkPackageError == nil || !strings.Contains(walkPackageError.Error(), "broken.go") {
		test.Fatalf("err = %v, want one naming broken.go", walkPackageError)
	}
}

// A site's call hash is its call's own source text: lines above it moving keep it, and an edit to the call moves it, so
// the build floor's baseline names a site by what it calls, never where it sits. Mutants that each fail it: the hash
// taken over the call's position; over the whole function.
func TestABuildSitesCallHashMovesWithItsCallAlone(test *testing.T) {
	test.Parallel()
	read := func(source string) Site {
		test.Helper()
		reading, walkPackageError := Walk("example.com/a", map[string][]byte{"a.go": []byte(source)}, nil)
		if walkPackageError != nil || len(reading.Sites) != 1 {
			test.Fatalf("%v, %+v", walkPackageError, reading)
		}
		return reading.Sites[0]
	}
	call := "func Run() {\n\texec.Command(os.Getenv(\"TOOL\")).Run()\n}\n"
	base := read("package a\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n)\n\n" + call)
	moved := read(
		"package a\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n)\n\n" +
			"// A comment above moves its line.\n\nvar unrelated = 1\n\n" + call,
	)
	edited := read("package a\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n)\n\n" + strings.Replace(call, "TOOL", "OTHER", 1))
	if base.Line == moved.Line || base.CallHash != moved.CallHash {
		test.Errorf(
			"a call that only moved: line %d to %d, hash %s to %s",
			base.Line, moved.Line, base.CallHash, moved.CallHash,
		)
	}
	if base.CallHash == edited.CallHash {
		test.Error("an edited call kept its hash")
	}
}
