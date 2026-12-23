package build_cache

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// sysrootHolding is a sysroot of one library that holds text.
func sysrootHolding(test *testing.T, text string) string {
	test.Helper()
	directory := test.TempDir()
	if writeError := os.WriteFile(filepath.Join(directory, "libc.a"), []byte(text), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	return directory
}

// A product built for WebAssembly, which says so by a flag or by its clang's report, is held by what the sysroot's
// files hold, wherever it is laid, and any other product's keys are the same with a sysroot, with another and with
// none. The files are read once in a process. Mutants: the sysroot left out; the sysroot held by every product; the
// sysroot read for every key.
//
// Not parallel: test.Setenv changes the whole process's environment.
func TestOnlyAWasiProductIsHeldByTheSysroot(test *testing.T) {
	withNoSetting(test)
	first, same, other := sysrootHolding(test, "one"), sysrootHolding(test, "one"), sysrootHolding(test, "two")
	for name, inputs := range map[string]Inputs{
		"by a flag":   {Name: "wasm", Flags: []string{"flag " + wasiTarget}},
		"by its tool": {Name: "wasm", Toolchain: []string{"clang " + wasiTarget + " --version: clang version 20"}},
	} {
		keys := map[string][2]string{}
		for _, sysroot := range []string{"", first, same, other} {
			test.Setenv(wasiSysroot, sysroot)
			keys[sysroot] = bothKeys(test, inputs)
		}
		if keys[first] != keys[same] {
			test.Errorf("%s: the same sysroot laid elsewhere moves the keys to %q, from %q", name, keys[same],
				keys[first])
		}
		for _, apart := range []string{"", other} {
			if keys[first][0] == keys[apart][0] || keys[first][1] == keys[apart][1] {
				test.Errorf("%s: another sysroot leaves the keys %q as %q", name, keys[apart], keys[first])
			}
		}
	}
	for _, sysroot := range []string{"", first, other} {
		test.Setenv(wasiSysroot, sysroot)
		if keys := bothKeys(test, plainInputs); keys != [2]string{plainKey, plainNameKey} {
			test.Errorf("a sysroot moves the keys of a product that isn't built with it to %q", keys)
		}
	}
	read, readError := sysrootValue(first)
	if readError != nil {
		test.Fatal(readError)
	}
	if writeError := os.WriteFile(filepath.Join(first, "libc.a"), []byte("three"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	if again, againError := sysrootValue(first); again != read || againError != nil {
		test.Errorf("the sysroot is read again in one process: %q, then %q (%v)", read, again, againError)
	}
}

// sortedNames are values' names in order.
func sortedNames[Value any](values map[string]Value) []string {
	var names []string
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// A recipe that builds for WebAssembly and never says so is found by how it builds, through its helpers, and one that
// says that target isn't, by a flag, a report or a runtime request made for it, itself or through a helper it hands the
// target. One that says this machine's target alone, or takes a native archive's flags, is found all the same. Mutants:
// what a recipe's helpers do left unfollowed; a compiler's `--wasm` taken for nothing; any target taken for
// WebAssembly's.
func TestARecipeThatForgetsItsWasiTargetIsFound(test *testing.T) {
	test.Parallel()
	const head = "package a\n\nimport (\n\t\"github.com/system-inc/adamic/go/compiler/build_cache\"\n" +
		"\t\"github.com/system-inc/adamic/go/compiler/native_runtime\"\n" +
		"\t\"github.com/system-inc/adamic/go/compiler/native/runtime_products\"\n)\n\n"
	const made = "func made() { build_cache.Product(nil, build_cache.Inputs{"
	const build = "}, build) }\nfunc build() { run("
	const wasm = build + "\"wasm32-wasi\") }\n"
	const request = "func flags(options native_runtime.Options) []string {\n" +
		"\trequest, _ := native_runtime.RuntimeRequestFor(options)\n\treturn request.Portable\n}\n"
	const report = "func tools(options native_runtime.Options) string {\n" +
		"\tresolved, _ := native_runtime.ResolveTarget(options)\n\treturn tool(\"--target=\" + resolved.Target)\n}\n"
	const table = "var variants = []native_runtime.Options{{Target: \"wasm32-wasi\"}}\n"
	for _, row := range []struct {
		name, source string
		forgets      bool
	}{
		{"native", made + build + "\"build\") }", false},
		{"by the target", made + build + "\"--target\", \"wasm32-wasi\") }", true},
		{"by the compiler", made + build + "\"worker\", \"--wasm\") }", true},
		{"by the sysroot", made + build + "os.Getenv(\"WASI_SYSROOT\")) }", true},
		{"said by a flag", made + "Flags: []string{\"--target=wasm32-wasi\"}" + wasm, false},
		{"said by a report", made + "Toolchain: tools(native_runtime.Options{Target: \"wasm32-wasi\"})" + wasm + report,
			false},
		{"said by a request", made + "Flags: flags(native_runtime.Options{Target: \"wasm32-wasi\"})" + wasm + request,
			false},
		{"said from a table", "func made() {\n\tfor _, variant := range variants {\n\t\tbuild_cache.Product(nil, " +
			"build_cache.Inputs{Flags: flags(variant)}, build)\n\t}\n}\nfunc build() { run(\"wasm32-wasi\") }\n" +
			table + request, false},
		{"handed by its caller", "func made(options native_runtime.Options) { build_cache.Product(nil, " +
			"build_cache.Inputs{Flags: flags(options)" + wasm + request, false},
		{"this machine's flag", made + "Flags: []string{\"--target=x86_64-linux-gnu\"}" + wasm, true},
		{"this machine's report", made + "Toolchain: tools(native_runtime.Options{})" + wasm + report, true},
		{"this machine's request", made + "Flags: flags(native_runtime.Options{Count: true})" + wasm + request, true},
		{"a native archive", made + "Flags: runtime_products.Archive(nil, \"release\")" + wasm, true},
	} {
		forgetful, _ := forgetfulRecipes(test, map[string]string{"a_test.go": head + row.source})
		var want []string
		if row.forgets {
			want = []string{"made"}
		}
		if !slices.Equal(forgetful, want) {
			test.Errorf("%s: the recipes that forget are %q, want %q", row.name, forgetful, want)
		}
	}
}

// Every recipe of the tree that builds for WebAssembly says its target in what it declares, so its key holds the
// sysroot (buildsForWasi). It sees some that do, or it reads the wrong folders.
func TestEveryRecipeThatBuildsForWasiNamesItsTarget(test *testing.T) {
	test.Parallel()
	// Reads: *.go
	root := repositoryRootForTest(test)
	directories := map[string]map[string]string{}
	walkError := filepath.WalkDir(filepath.Join(root, "go"), func(at string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		if entry.IsDir() && (entry.Name() == "testdata" || entry.Name() == "node_modules" ||
			at == filepath.Join(root, "go", "compiler", "build_cache")) {
			return filepath.SkipDir
		}
		if entry.IsDir() || filepath.Ext(at) != ".go" {
			return nil
		}
		contents, readError := os.ReadFile(at)
		if readError != nil {
			return readError
		}
		directory := filepath.Dir(at)
		if directories[directory] == nil {
			directories[directory] = map[string]string{}
		}
		directories[directory][entry.Name()] = string(contents)
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	seen := 0
	for _, directory := range sortedNames(directories) {
		forgetful, building := forgetfulRecipes(test, directories[directory])
		if seen += len(building); len(building) > 0 {
			test.Logf("%s builds for wasm32-wasi in %q", directory, building)
		}
		for _, recipe := range forgetful {
			test.Errorf("%s in %s asks for a product built for wasm32-wasi and never says so in what it declares, so "+
				"its key doesn't hold the sysroot it's linked with: read its clang's report with "+
				"`--target=wasm32-wasi`, or give it the request's Portable flags", recipe, directory)
		}
	}
	if seen == 0 {
		test.Error("no recipe of the tree builds for wasm32-wasi, so this reads the wrong folders")
	}
}
