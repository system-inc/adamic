package build_sites

import (
	"strconv"
	"testing"
)

// A program bound once to toolchain.Path of a constant name with no slash is the tool by that name: Path resolves such
// a name from the tools' directories or `$PATH`, never from the tree. Anything looser stays the function result it is.
// Mutants that each fail it: a name with a slash taken as a tool (the slash case); the tool read as a program the floor
// never judges, a built one, so go is no longer go (the go case, whose Go and targets it drops).
func TestBuildSiteToolchainPathOfABareNameIsTheTool(test *testing.T) {
	test.Parallel()
	execSite := func(line int, program Value, arguments []Value, unknown string) Site {
		return Site{
			File:      "fixture.go",
			Line:      line,
			Function:  "run",
			Call:      "exec.Command",
			Kind:      "Exec",
			Program:   program,
			Directory: knownSite(""),
			Arguments: arguments,
			Unknown:   unknown,
		}
	}
	cases := []struct {
		name, body string
		want       func(line int) Site
	}{
		{"a bare name", `func run() {
	tool, pathError := toolchain.Path("make")
	if pathError != nil {
		return
	}
	exec.Command(tool, "-C", "a") // LSite
}
`, func(line int) Site {
			return execSite(line, knownSite("make"), knownSites("-C", "a"), "")
		}},
		{"a bare name through a local bound once", `func run() {
	found, _ := toolchain.Path("make")
	tool := found
	exec.Command(tool, "-C", "a") // LSite
}
`, func(line int) Site {
			return execSite(line, knownSite("make"), knownSites("-C", "a"), "")
		}},
		{"a name with a slash", `func run() {
	tool, _ := toolchain.Path("./bin/make")
	exec.Command(tool, "-C", "a") // LSite
}
`, func(line int) Site {
			return execSite(
				line,
				unreadSite("a function result"),
				knownSites("-C", "a"),
				"the program is a function result",
			)
		}},
		{"a name that isn't a constant", `func run() {
	tool, _ := toolchain.Path(os.Getenv("CC"))
	exec.Command(tool, "-C", "a") // LSite
}
`, func(line int) Site {
			return execSite(
				line,
				unreadSite("a function result"),
				knownSites("-C", "a"),
				"the program is a function result",
			)
		}},
		{"a binding assigned again", `func run(wide bool) {
	tool, _ := toolchain.Path("make")
	if wide {
		tool, _ = toolchain.Path("gmake")
	}
	exec.Command(tool, "-C", "a") // LSite
}
`, func(line int) Site {
			return execSite(
				line,
				unreadSite("a variable assigned twice"),
				knownSites("-C", "a"),
				"the program is a variable assigned twice",
			)
		}},
		{"a parameter bound to it", `func run(tool string) {
	tool, _ = toolchain.Path("make")
	exec.Command(tool, "-C", "a") // LSite
}
`, func(line int) Site {
			return execSite(
				line,
				unreadSite("a parameter assigned in its function"),
				knownSites("-C", "a"),
				"the program is partly a parameter",
			)
		}},
		{"go", `func run() {
	goTool, _ := toolchain.Path("go")
	exec.Command(goTool, "build", "./a") // LSite
}
`, func(line int) Site {
			site := execSite(line, knownSite("go"), knownSites("build", "./a"), "")
			site.Go = true
			site.Targets = knownSites("./a")
			return site
		}},
		{"a target, which isn't a program", `func run(t *testing.T) {
	tool, _ := toolchain.Path("make")
	build_cache.GoBuild(t, "x", tool, nil) // LSite
}
`, func(line int) Site {
			return Site{
				File:     "fixture.go",
				Line:     line,
				Function: "run",
				Call:     "build_cache.GoBuild",
				Kind:     "Build",
				Module:   knownSite(""),
				Targets:  []Value{unreadSite("a function result")},
				Unknown:  "a target is a function result",
			}
		}},
	}
	for _, held := range cases {
		test.Run(held.name, func(subtest *testing.T) {
			subtest.Parallel()
			source := "package fixture\n\n" + buildSiteFixtureImports + "\n" + held.body
			reading := walkBuildSiteFixture(subtest, source, nil)
			assertBuildSites(subtest, reading.Sites, []Site{held.want(buildSiteLine(subtest, source, "LSite"))})
		})
	}
}

// A wrapper whose program is its parameter is read at a call that passes the tool: the call is the site, its program
// the tool's name, as CachedRuntime's callers pass the compiler toolchain.Path resolves.
func TestBuildSiteToolchainPathThroughAWrappersProgram(test *testing.T) {
	test.Parallel()
	source := "package fixture\n\n" + buildSiteFixtureImports + `
func makeIn(tool string, arguments ...string) {
	exec.Command(tool, arguments...).Run()
}

func run() {
	tool, _ := toolchain.Path("make")
	makeIn(tool, "-C", "a") // LCall
}
`
	reading := walkBuildSiteFixture(test, source, nil)
	call := buildSiteLine(test, source, "LCall")
	assertBuildSites(test, reading.Sites, []Site{{
		File:      "fixture.go",
		Line:      call,
		Function:  "run",
		Call:      "example.com/fixture.makeIn",
		Kind:      "Exec",
		Program:   knownSite("make"),
		Directory: knownSite(""),
		Arguments: knownSites("-C", "a"),
		Through:   []string{"fixture.go:" + strconv.Itoa(call) + " example.com/fixture.makeIn"},
	}})
}
