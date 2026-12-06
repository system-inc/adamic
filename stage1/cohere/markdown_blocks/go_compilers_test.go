package markdown_blocks

import (
	"maps"
	"os"
	"slices"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/toolchain"
)

// markdownGoBuild is one Go build's key, by the compilers go builds it with.
type markdownGoBuild struct {
	name   string
	inputs func(markdownCompilers) build_cache.Inputs
}

// markdownGoBuilds are every Go build in the package whose key names the compilers: the text builds and each grain
// recipe's Go oracle.
func markdownGoBuilds() []markdownGoBuild {
	var builds []markdownGoBuild
	for _, target := range []string{"go", "formatter", "generator"} {
		builds = append(builds, markdownGoBuild{
			"text " + target,
			func(compilers markdownCompilers) build_cache.Inputs { return textGoProductInputs(target, compilers) },
		})
	}
	for _, name := range slices.Sorted(maps.Keys(grainRecipes)) {
		builds = append(builds, markdownGoBuild{
			"grain " + name,
			func(compilers markdownCompilers) build_cache.Inputs { return grainGoInputs(name, compilers) },
		})
	}
	return builds
}

// Each Go build's key moves with the C or C++ compiler go builds it with, and with the C compiler's report, so a
// changed compiler misses rather than reading a product another one built.
func TestMarkdownGoBuildsRekeyCompiler(test *testing.T) {
	test.Parallel()
	root := markdownLayoutProductRoot(test)
	compilers := markdownCompilers{"clang", "clang++", "clang version 18.1.8"}
	for _, build := range markdownGoBuilds() {
		key := build_cache.NameKey(root, build.inputs(compilers))
		for _, other := range []markdownCompilers{
			{"gcc", "clang++", compilers.report},
			{"clang", "g++", compilers.report},
			{"clang", "clang++", "clang version 19.1.7"},
		} {
			if otherKey := build_cache.NameKey(root, build.inputs(other)); otherKey == key {
				test.Fatalf("%s: compilers %+v kept its key %s", build.name, other, key[:12])
			}
		}
		test.Logf("%s key %s moves with CC, CXX and the C compiler's report", build.name, key[:12])
	}
}

// The compilers the Go builds' keys name are read from toolchain.Environment, the environment go runs under, not from
// the caller's: with CC and CXX unset that is clang and clang++, which a reader of os.Getenv would key as empty while
// go ran clang, and a CC the caller sets moves the key.
// Not parallel: it sets the process's CC and CXX.
func TestMarkdownGoBuildsKeyTheCompilersEnvironmentGivesGo(test *testing.T) {
	root := markdownLayoutProductRoot(test)
	test.Setenv("CC", "")
	test.Setenv("CXX", "")
	defaults := markdownGoCompilers()
	builds := markdownGoBuilds()
	keys := map[string]string{}
	// clang and clang++ for the build's triple (toolchain.Compilers, #5xsd2ha).
	cCompiler, cPlusPlus := toolchain.Compilers(os.Environ())
	for _, build := range builds {
		inputs := build.inputs(defaults)
		if !slices.Contains(inputs.Flags, "CC="+cCompiler) ||
			!slices.Contains(inputs.Flags, "CXX="+cPlusPlus) ||
			!slices.Contains(inputs.Toolchain, build_cache.CompilerReport("clang")) {
			test.Fatalf(
				"with CC and CXX unset, %s's key names %+v, want clang, clang++ and clang's report",
				build.name,
				defaults,
			)
		}
		keys[build.name] = build_cache.NameKey(root, inputs)
	}
	test.Setenv("CC", "cc")
	moved := markdownGoCompilers()
	if moved.cCompiler != "cc" || moved.report == defaults.report {
		test.Fatalf("CC=cc read as %+v", moved)
	}
	for _, build := range builds {
		if build_cache.NameKey(root, build.inputs(moved)) == keys[build.name] {
			test.Fatalf("CC=cc kept %s's key", build.name)
		}
	}
	test.Logf("unset: %s and %s; CC=cc moves every Go build's key", defaults.cCompiler, defaults.cPlusPlus)
}
