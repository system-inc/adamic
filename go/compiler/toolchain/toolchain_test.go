package toolchain

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// executableAt writes a script that prints what it is at path.
func executableAt(test *testing.T, path string) {
	test.Helper()
	if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if writeError := child_guard.WriteProgram(path, []byte("#!/bin/sh\necho "+path+"\n")); writeError != nil {
		test.Fatal(writeError)
	}
}

// A tool is found under ADAMIC_TOOLS as env.sh lays it out, bin before go/bin, ahead of one first on `PATH`; a tool not
// there is `PATH`'s outside a sandbox, and an error naming where it looked inside one. Mutants: `PATH` asked first;
// go/bin before bin; the sandbox falling back to `PATH`.
// Not parallel: test.Setenv.
func TestAToolIsFoundUnderTheToolsDirectoryAndOnlyThereInASandbox(test *testing.T) {
	tools, elsewhere := test.TempDir(), test.TempDir()
	executableAt(test, filepath.Join(tools, "bin", "adamic-fake-tool"))
	executableAt(test, filepath.Join(tools, "go", "bin", "adamic-fake-tool"))
	executableAt(test, filepath.Join(tools, "go", "bin", "adamic-fake-go"))
	executableAt(test, filepath.Join(elsewhere, "adamic-fake-tool"))
	executableAt(test, filepath.Join(elsewhere, "adamic-fake-go"))
	executableAt(test, filepath.Join(elsewhere, "adamic-fake-other"))
	test.Setenv("PATH", elsewhere)
	test.Setenv("ADAMIC_TOOLS", tools)
	test.Setenv("ADAMIC_SANDBOX", "")
	for name, want := range map[string]string{
		"adamic-fake-tool":  filepath.Join(tools, "bin", "adamic-fake-tool"),
		"adamic-fake-go":    filepath.Join(tools, "go", "bin", "adamic-fake-go"),
		"adamic-fake-other": filepath.Join(elsewhere, "adamic-fake-other"),
		"/bin/sh":           "/bin/sh",
	} {
		if got, pathError := Path(name); pathError != nil || got != want {
			test.Errorf("Path(%q) = %q, %v; want %q", name, got, pathError, want)
		}
	}
	test.Setenv("ADAMIC_SANDBOX", "1")
	if got, pathError := Path(
		"adamic-fake-tool",
	); pathError != nil || got != filepath.Join(tools, "bin", "adamic-fake-tool") {
		test.Errorf("in a sandbox, Path(adamic-fake-tool) = %q, %v", got, pathError)
	}
	if got, pathError := Path(
		"adamic-fake-other",
	); pathError == nil || !strings.Contains(pathError.Error(), filepath.Join(tools, "bin")) {
		test.Errorf("in a sandbox, a tool only on PATH resolved: %q, %v", got, pathError)
	}
	if runError := Command(
		"adamic-fake-other",
	).Run(); runError == nil || !strings.Contains(runError.Error(), "ADAMIC_SANDBOX=1") {
		test.Errorf("in a sandbox, a command for a tool only on PATH ran: %v", runError)
	}
	test.Setenv("ADAMIC_TOOLS", "")
	if got, pathError := Path(
		"adamic-fake-tool",
	); pathError == nil || !strings.Contains(pathError.Error(), "ADAMIC_TOOLS is unset") {
		test.Errorf("in a sandbox with no tools directory, Path(adamic-fake-tool) = %q, %v", got, pathError)
	}
	test.Setenv("ADAMIC_SANDBOX", "")
	if got, pathError := Path(
		"adamic-fake-tool",
	); pathError != nil || got != filepath.Join(elsewhere, "adamic-fake-tool") {
		test.Errorf("with no tools directory, Path(adamic-fake-tool) = %q, %v; want PATH's", got, pathError)
	}
}

// values is an environment as a map, the last setting of a name winning, as exec.Cmd takes it.
func values(environment []string) map[string]string {
	found := map[string]string{}
	for _, setting := range environment {
		name, value, _ := strings.Cut(setting, "=")
		found[name] = value
	}
	return found
}

// Environment passes what the key reads, the locations a build needs and nothing else; it turns go's configuration file
// off, and the request's own settings win. `PATH` puts the tools directory first, once. Mutants: the whole environment
// passed; `GOENV` left as the caller had it; a setting of GoSettings dropped; the tools directory not put first.
// Not parallel: test.Setenv.
func TestAToolsEnvironmentIsWhatTheKeyReadsAndNothingElse(test *testing.T) {
	tools := test.TempDir()
	if createDirectoryError := os.MkdirAll(filepath.Join(tools, "bin"), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	test.Setenv("ADAMIC_TOOLS", tools)
	test.Setenv(
		"PATH",
		"/usr/bin"+string(filepath.ListSeparator)+filepath.Join(tools, "bin")+string(filepath.ListSeparator)+"/bin",
	)
	for _, name := range GoSettings {
		test.Setenv(name, "set-"+name)
	}
	for name, value := range map[string]string{
		"HOME":                 "/home/someone",
		"TMPDIR":               "/scratch",
		"GOCACHE":              "/cache",
		"GOCACHEPROG":          "/bin/cacheprog",
		"ADAMIC_GOCACHE_STORE": "off",
		"GOCOVERDIR":           "/scratch/cover",
		// None of these may reach a tool.
		"ADAMIC_JUNK":     "/tmp",
		"GOENV":           "/elsewhere/go.env",
		"GIT_DIR":         "/nonexistent",
		"GIT_INDEX_FILE":  "/nonexistent",
		"GOROOT":          "/other/go",
		"GODEBUG":         "x=1",
		"GO111MODULE":     "off",
		"SDKROOT":         "/sdk",
		"LD_LIBRARY_PATH": "/lib",
		"ZERO_AR_DATE":    "",
	} {
		test.Setenv(name, value)
	}
	environment := values(Environment("GOFLAGS=-tags=request", "EXTRA=1"))
	for _, name := range GoSettings {
		if want := "set-" + name; name != "GOFLAGS" && environment[name] != want {
			test.Errorf("%s = %q, want %q: the key reads it, so the build must see it", name, environment[name], want)
		}
	}
	for name, want := range map[string]string{
		"GOFLAGS":              "-tags=request",
		"EXTRA":                "1",
		"HOME":                 "/home/someone",
		"TMPDIR":               "/scratch",
		"GOCACHE":              "/cache",
		"GOCACHEPROG":          "/bin/cacheprog",
		"ADAMIC_GOCACHE_STORE": "off",
		"GOENV":                "off",
		"ZERO_AR_DATE":         "1",
		"GOCOVERDIR":           "/scratch/cover",
		"PATH": filepath.Join(tools, "bin") +
			string(filepath.ListSeparator) +
			"/usr/bin" +
			string(filepath.ListSeparator) +
			"/bin",
	} {
		if environment[name] != want {
			test.Errorf("%s = %q, want %q", name, environment[name], want)
		}
	}
	for _, name := range []string{
		"ADAMIC_JUNK",
		"GIT_DIR",
		"GIT_INDEX_FILE",
		"GOROOT",
		"GODEBUG",
		"GO111MODULE",
		"SDKROOT",
		"LD_LIBRARY_PATH",
		"ADAMIC_TOOLS",
	} {
		if value, ok := environment[name]; ok {
			test.Errorf("%s=%s reached a tool's environment", name, value)
		}
	}
	git := values(GitEnvironment())
	for name, want := range map[string]string{
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
		"LC_ALL":              "C",
		"TMPDIR":              "/scratch",
	} {
		if git[name] != want {
			test.Errorf("git's %s = %q, want %q", name, git[name], want)
		}
	}
	for _, name := range []string{"HOME", "GIT_DIR", "GIT_INDEX_FILE", "ADAMIC_JUNK", "GOFLAGS"} {
		if _, ok := git[name]; ok {
			test.Errorf("%s reached git's environment", name)
		}
	}
	if !slices.Contains(GitEnvironment("GIT_DIR=/request"), "GIT_DIR=/request") {
		test.Error("a request's own setting didn't reach git")
	}
}

// git's ownership check is lifted only for the image's own checkouts: a gate input naming a clean absolute path under
// the image's prefix, to a directory no one may write, named with its links resolved. A writable one, one outside the
// prefix, one spelled with `..`, a link under the prefix to a tree elsewhere, a file and one missing are left to git's
// check, and one named twice is named once. Mutants: the write bit unread (the writable checkout is trusted); the
// prefix unread (the one outside is); the path's spelling unread (the one through `..` is); the link unresolved (the
// link to the tree elsewhere is).
func TestGitTrustsOnlyTheImagesReadOnlyCheckouts(test *testing.T) {
	test.Parallel()
	prefix := test.TempDir() + string(filepath.Separator)
	elsewhere := test.TempDir()
	laid := func(directory string, mode os.FileMode) string {
		test.Helper()
		if createDirectoryError := os.MkdirAll(directory, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if changeModeError := os.Chmod(directory, mode); changeModeError != nil {
			test.Fatal(changeModeError)
		}
		return directory
	}
	readOnly := laid(filepath.Join(prefix, "typescript-source"), 0o555)
	writable := laid(filepath.Join(prefix, "cycle-ledger-source"), 0o755)
	outside := laid(filepath.Join(elsewhere, "prettier-fixtures"), 0o555)
	linked := filepath.Join(prefix, "linked")
	if linkError := os.Symlink(outside, linked); linkError != nil {
		test.Fatal(linkError)
	}
	// git names a repository by its path with its links resolved, as a temporary directory under a linked /var has.
	trusted, resolveError := filepath.EvalSymlinks(readOnly)
	if resolveError != nil {
		test.Fatal(resolveError)
	}
	file := filepath.Join(prefix, "file")
	if writeError := os.WriteFile(file, []byte("x\n"), 0o444); writeError != nil {
		test.Fatal(writeError)
	}
	for _, each := range []struct {
		name   string
		inputs map[string]string
		want   []string
	}{
		{
			"a read-only checkout under the prefix",
			map[string]string{"ADAMIC_TYPESCRIPT_SOURCE": readOnly},
			[]string{trusted},
		},
		{"a writable one", map[string]string{"ADAMIC_CYCLE_LEDGER_ROOT": writable}, nil},
		{"one outside the prefix", map[string]string{"ADAMIC_CSS_FIXTURES": outside}, nil},
		{"one spelled through ..", map[string]string{
			"ADAMIC_CSS_FIXTURES": filepath.Join(prefix, "x") + string(filepath.Separator) + ".." +
				string(filepath.Separator) + "typescript-source",
		}, nil},
		{"a file", map[string]string{"ADAMIC_CSS_FIXTURES": file}, nil},
		{"one missing", map[string]string{"ADAMIC_CSS_FIXTURES": filepath.Join(prefix, "missing")}, nil},
		{"a relative one", map[string]string{"ADAMIC_CSS_FIXTURES": "typescript-source"}, nil},
		{"one named twice", map[string]string{
			"ADAMIC_TYPESCRIPT_SOURCE": readOnly,
			"ADAMIC_CYCLE_LEDGER_ROOT": readOnly,
		}, []string{trusted}},
		{"a link under the prefix to a tree elsewhere", map[string]string{"ADAMIC_CSS_FIXTURES": linked}, nil},
		{"another variable", map[string]string{"ADAMIC_JUNK": readOnly}, nil},
	} {
		got := imageCheckouts(prefix, func(name string) string { return each.inputs[name] })
		if !slices.Equal(got, each.want) {
			test.Errorf("%s: trusted %q, want %q", each.name, got, each.want)
		}
	}
}

// git's configuration numbers its settings, the home's two files first and then a safe.directory for each of the
// image's checkouts, and with none it is the two alone. Mutant: the count left at the home's two (git reads no
// safe.directory).
func TestGitConfigurationNumbersEachSetting(test *testing.T) {
	test.Parallel()
	checkout := imagePrefix + "typescript-source"
	git := values(gitConfiguration([]string{checkout}))
	for name, want := range map[string]string{
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
		"GIT_CONFIG_COUNT":    "3",
		"GIT_CONFIG_KEY_0":    "core.excludesFile",
		"GIT_CONFIG_VALUE_0":  os.DevNull,
		"GIT_CONFIG_KEY_1":    "core.attributesFile",
		"GIT_CONFIG_VALUE_1":  os.DevNull,
		"GIT_CONFIG_KEY_2":    "safe.directory",
		"GIT_CONFIG_VALUE_2":  checkout,
		"LC_ALL":              "C",
	} {
		if git[name] != want {
			test.Errorf("git's %s = %q, want %q", name, git[name], want)
		}
	}
	if none := values(gitConfiguration(nil)); none["GIT_CONFIG_COUNT"] != "2" || none["GIT_CONFIG_KEY_2"] != "" {
		test.Errorf("with no checkout, git's configuration is %v, want the home's two files alone", none)
	}
}

// git's ownership check is lifted for a product only in the runner's read-only shared cache: while
// ADAMIC_BUILD_OUTPUT_DIR names the job's writable layer, a repository under ADAMIC_BUILD_CACHE_DIR's resolved root,
// apart from the layer, the root and the repository each owned by root and closed to group and other, is named with
// its links resolved, from its own directory or one inside it, through a link to the root, and at 0755 as at 0555. A
// product group may write, a job's own product, one outside the root, one with the layer or the root unset, a link
// under the root to a tree elsewhere, one in the layer, one in a layer under the root, a root another user owns, a
// root group may write and a directory in no repository are left to git's check. Mutants: the product's group and
// other bits unread (the product group may write is named); the product's owner unread (the job's own 0755 product
// is); the root unread (the one outside is); named with the layer unset; the layer unread (the one in a layer under
// the root is); the root's owner unread (the root another user owns names its product); the root's group and other
// bits unread (the root group may write names its product).
func TestGitTrustsOnlyProductsInTheRunnersReadOnlySharedCache(test *testing.T) {
	test.Parallel()
	laid := func(directory string, mode os.FileMode) string {
		test.Helper()
		if createDirectoryError := os.MkdirAll(directory, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if changeModeError := os.Chmod(directory, mode); changeModeError != nil {
			test.Fatal(changeModeError)
		}
		return directory
	}
	// repository lays a repository at directory, a .git and a src inside it, then sets its mode, restored before the
	// temporary directory's removal, which a directory with no write bit would refuse.
	repository := func(directory string, mode os.FileMode) string {
		test.Helper()
		for _, inside := range []string{".git", "src"} {
			createDirectoryError := os.MkdirAll(filepath.Join(directory, inside), 0o755)
			if createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
		}
		test.Cleanup(func() {
			// Ignored: a mode that won't restore fails the temporary directory's removal, which says so itself.
			os.Chmod(directory, 0o755)
		})
		return laid(directory, mode)
	}
	resolvedOf := func(path string) string {
		test.Helper()
		resolvedPath, resolveError := filepath.EvalSymlinks(path)
		if resolveError != nil {
			test.Fatal(resolveError)
		}
		return resolvedPath
	}
	cache := laid(filepath.Join(test.TempDir(), "cache"), 0o755)
	layer := laid(filepath.Join(test.TempDir(), "layer"), 0o755)
	product := repository(filepath.Join(cache, "product"), 0o555)
	ownersWrite := repository(filepath.Join(cache, "owners-write"), 0o755)
	groupWrite := repository(filepath.Join(cache, "group-write"), 0o775)
	jobs := repository(filepath.Join(cache, "jobs"), 0o755)
	outside := repository(filepath.Join(test.TempDir(), "outside"), 0o555)
	inLayer := repository(filepath.Join(layer, "product"), 0o555)
	unrepository := laid(filepath.Join(cache, "unrepository"), 0o555)
	linked := filepath.Join(cache, "linked")
	if linkError := os.Symlink(outside, linked); linkError != nil {
		test.Fatal(linkError)
	}
	cacheLink := filepath.Join(test.TempDir(), "cache-link")
	if linkError := os.Symlink(cache, cacheLink); linkError != nil {
		test.Fatal(linkError)
	}
	nested := laid(filepath.Join(test.TempDir(), "nested"), 0o755)
	nestedLayer := laid(filepath.Join(nested, "layer"), 0o755)
	inNestedLayer := repository(filepath.Join(nestedLayer, "product"), 0o555)
	groupWritable := laid(filepath.Join(test.TempDir(), "group-writable"), 0o775)
	inGroupWritable := repository(filepath.Join(groupWritable, "product"), 0o555)
	trusted := resolvedOf(product)
	// ownedExcept is root's ownership of every path but those, which a job owns.
	ownedExcept := func(paths ...string) func(string, fs.FileInfo) bool {
		return func(path string, _ fs.FileInfo) bool { return !slices.Contains(paths, path) }
	}
	rootOwned := ownedExcept(resolvedOf(jobs))
	for _, each := range []struct {
		name      string
		directory string
		inputs    map[string]string
		owned     func(string, fs.FileInfo) bool
		want      string
	}{
		{"a read-only product under the root", product, map[string]string{}, rootOwned, trusted},
		{"a directory inside it", filepath.Join(product, "src"), map[string]string{}, rootOwned, trusted},
		{"the root through a link", filepath.Join(cacheLink, "product", "src"), map[string]string{
			"ADAMIC_BUILD_CACHE_DIR": cacheLink,
		}, rootOwned, trusted},
		{"a product root may write", ownersWrite, map[string]string{}, rootOwned, resolvedOf(ownersWrite)},
		{"a product group may write", groupWrite, map[string]string{}, rootOwned, ""},
		{"a job's own product", jobs, map[string]string{}, rootOwned, ""},
		{"one outside the root", outside, map[string]string{}, rootOwned, ""},
		{"the layer unset", product, map[string]string{"ADAMIC_BUILD_OUTPUT_DIR": ""}, rootOwned, ""},
		{"the root unset", product, map[string]string{"ADAMIC_BUILD_CACHE_DIR": ""}, rootOwned, ""},
		{"a link under the root to a tree elsewhere", linked, map[string]string{}, rootOwned, ""},
		{"one in the layer", inLayer, map[string]string{}, rootOwned, ""},
		{"one in a layer under the root", inNestedLayer, map[string]string{
			"ADAMIC_BUILD_CACHE_DIR":  nested,
			"ADAMIC_BUILD_OUTPUT_DIR": nestedLayer,
		}, rootOwned, ""},
		{"a root another user owns", product, map[string]string{}, ownedExcept(resolvedOf(cache)), ""},
		{"a root group may write", inGroupWritable, map[string]string{
			"ADAMIC_BUILD_CACHE_DIR": groupWritable,
		}, rootOwned, ""},
		{"a directory in no repository", unrepository, map[string]string{}, rootOwned, ""},
	} {
		inputs := map[string]string{"ADAMIC_BUILD_CACHE_DIR": cache, "ADAMIC_BUILD_OUTPUT_DIR": layer}
		for name, value := range each.inputs {
			inputs[name] = value
		}
		lookup := func(name string) string { return inputs[name] }
		if got := sharedProduct(each.directory, lookup, each.owned); got != each.want {
			test.Errorf("%s: trusted %q, want %q", each.name, got, each.want)
		}
	}
}

// git reading a product runs only a command that reads refs and objects, with core.fsmonitor and core.hooksPath
// emptied on its command line and safe.directory only for the product sharedProduct names; any other command, or a
// reading command's option that runs a program the repository names, fails as it starts, naming nothing. Run in a
// repository of the test's own, the arguments read it. Mutants: core.fsmonitor left as the repository has it; reading
// unread (checkout runs).
func TestGitReadingAProductReadsOnlyRefsAndObjects(test *testing.T) {
	test.Parallel()
	for _, each := range []struct {
		product string
		want    []string
	}{
		{"", []string{"-c", "core.fsmonitor=", "-c", "core.hooksPath=", "rev-parse", "HEAD"}},
		{"/cache/product", []string{
			"-c", "core.fsmonitor=", "-c", "core.hooksPath=", "-c", "safe.directory=/cache/product",
			"rev-parse", "HEAD",
		}},
	} {
		if got := readArguments(each.product, []string{"rev-parse", "HEAD"}); !slices.Equal(got, each.want) {
			test.Errorf("reading %q: arguments %q, want %q", each.product, got, each.want)
		}
	}
	for _, refused := range [][]string{
		nil,
		{"checkout", "--detach"},
		{"archive", "HEAD"},
		{"-c", "core.fsmonitor=/bin/sh", "rev-parse"},
		{"cat-file", "--textconv", "HEAD:file"},
		{"cat-file", "--filters", "HEAD:file"},
	} {
		if command := GitReadIn(test.Context(), test.TempDir(), refused...); command.Err == nil {
			test.Errorf("git %q ran as a read", refused)
		}
	}
	directory := test.TempDir()
	if output, initError := GitCommandIn(directory, "init", "--quiet").CombinedOutput(); initError != nil {
		test.Fatalf("git init: %v\n%s", initError, output)
	}
	command := GitReadIn(test.Context(), directory, "rev-parse", "--is-inside-work-tree")
	if output, outputError := command.Output(); outputError != nil || strings.TrimSpace(string(output)) != "true" {
		test.Errorf("git %q read %q (%v), want true", command.Args, output, outputError)
	}
	if command.Dir != directory || !slices.Contains(command.Env, "PWD="+directory) ||
		!slices.Contains(command.Env, "GIT_CONFIG_NOSYSTEM=1") {
		test.Errorf("git read ran in %q with %v, want GitEnvironment in %q", command.Dir, command.Env, directory)
	}
}

// numberedSettings are the settings an environment gives git through GIT_CONFIG_COUNT, each a name and its value, or
// an error when the numbering isn't whole: a count, then a key and a value for each index below it, each set once, and
// no key past it.
func numberedSettings(environment []string) ([][2]string, error) {
	count, keys := -1, 0
	found := map[string]string{}
	for _, setting := range environment {
		name, value, _ := strings.Cut(setting, "=")
		if name == "GIT_CONFIG_COUNT" {
			if _, scanError := fmt.Sscanf(value, "%d", &count); scanError != nil {
				return nil, fmt.Errorf("GIT_CONFIG_COUNT=%s: %w", value, scanError)
			}
		}
		if !strings.HasPrefix(name, "GIT_CONFIG_KEY_") && !strings.HasPrefix(name, "GIT_CONFIG_VALUE_") {
			continue
		}
		if strings.HasPrefix(name, "GIT_CONFIG_KEY_") {
			keys++
		}
		if _, set := found[name]; set {
			return nil, fmt.Errorf("%s set twice", name)
		}
		found[name] = value
	}
	if count != keys {
		return nil, fmt.Errorf("GIT_CONFIG_COUNT=%d over %d keys", count, keys)
	}
	var settings [][2]string
	for index := range count {
		key, hasKey := found[fmt.Sprintf("GIT_CONFIG_KEY_%d", index)]
		value, hasValue := found[fmt.Sprintf("GIT_CONFIG_VALUE_%d", index)]
		if !hasKey || !hasValue {
			return nil, fmt.Errorf("index %d of %d has no key or no value", index, count)
		}
		settings = append(settings, [2]string{key, value})
	}
	return settings, nil
}

// A child process reading a product gets git's trust through its environment as GitReadIn's git gets it on its command
// line: the home's two files, core.fsmonitor and core.hooksPath emptied, and safe.directory only for the repository
// sharedProduct names, a read-only product under the shared cache's root, by its resolved path, all in one numbering
// whose count is its number of keys, indexes 0 to count less one. Appended after an environment holding a stale count
// and a stale safe.directory of `*`, as a child inherits them, it is what git reads: git's own listing of its command
// scope is the same settings, and the stale trust is gone. A job's own product, one group may write and one outside
// the root get nothing at all, so the child's git runs as it would have. gitReadOn puts the product's configuration on
// the child's command alone, the test process's own environment unchanged, and with no product leaves the command's
// environment as it was, unset or set. Mutants: safe.directory always named (the job's own product is trusted); the
// product's owner unread (so is the job's); its group and other bits unread (the one group may write is); the nil
// return dropped (the job's own product gets the configuration with no safe.directory); core.fsmonitor dropped; the
// count one short (git reads no safe.directory); gitReadOn setting the configuration in its own process.
func TestAChildReadingAProductGetsGitsTrustThroughItsEnvironment(test *testing.T) {
	test.Parallel()
	// repository lays a repository at directory, a .git inside it, then sets its mode, restored before the temporary
	// directory's removal, which a directory with no write bit would refuse.
	repository := func(directory string, mode os.FileMode) string {
		test.Helper()
		if createDirectoryError := os.MkdirAll(filepath.Join(directory, ".git"), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		test.Cleanup(func() {
			// Ignored: a mode that won't restore fails the temporary directory's removal, which says so itself.
			os.Chmod(directory, 0o755)
		})
		if changeModeError := os.Chmod(directory, mode); changeModeError != nil {
			test.Fatal(changeModeError)
		}
		return directory
	}
	cache, layer := filepath.Join(test.TempDir(), "cache"), test.TempDir()
	product := repository(filepath.Join(cache, "product"), 0o555)
	jobs := repository(filepath.Join(cache, "jobs"), 0o755)
	groupWrite := repository(filepath.Join(cache, "group-write"), 0o775)
	outside := repository(filepath.Join(test.TempDir(), "outside"), 0o555)
	if changeModeError := os.Chmod(cache, 0o755); changeModeError != nil {
		test.Fatal(changeModeError)
	}
	resolvedOf := func(path string) string {
		test.Helper()
		resolvedPath, resolveError := filepath.EvalSymlinks(path)
		if resolveError != nil {
			test.Fatal(resolveError)
		}
		return resolvedPath
	}
	inputs := map[string]string{"ADAMIC_BUILD_CACHE_DIR": cache, "ADAMIC_BUILD_OUTPUT_DIR": layer}
	lookup := func(name string) string { return inputs[name] }
	ownedByRootButJobs := func(path string, _ fs.FileInfo) bool { return path != resolvedOf(jobs) }
	home := [][2]string{{"core.excludesFile", os.DevNull}, {"core.attributesFile", os.DevNull}}
	emptied := [][2]string{{"core.fsmonitor", ""}, {"core.hooksPath", ""}}
	for _, each := range []struct {
		name      string
		directory string
	}{
		{"a job's own product", jobs},
		{"a product group may write", groupWrite},
		{"one outside the root", outside},
	} {
		if environment := gitReadEnvironment(each.directory, lookup, ownedByRootButJobs); environment != nil {
			test.Errorf("%s: %q, want nothing", each.name, environment)
		}
	}
	for _, each := range []struct {
		name      string
		directory string
		want      [][2]string
	}{
		{"a read-only product under the root", product, slices.Concat(
			home, emptied, [][2]string{{"safe.directory", resolvedOf(product)}},
		)},
		{"a directory inside it", filepath.Join(product, ".git"), slices.Concat(
			home, emptied, [][2]string{{"safe.directory", resolvedOf(product)}},
		)},
	} {
		environment := gitReadEnvironment(each.directory, lookup, ownedByRootButJobs)
		settings, numberingError := numberedSettings(environment)
		if numberingError != nil {
			test.Errorf("%s: %v in %q", each.name, numberingError, environment)
			continue
		}
		if !slices.Equal(settings, each.want) {
			test.Errorf("%s: settings %q, want %q", each.name, settings, each.want)
		}
		if slices.Contains(settings, [2]string{"safe.directory", "*"}) {
			test.Errorf("%s: every repository trusted", each.name)
		}
		named := values(environment)
		for name, want := range map[string]string{
			"GIT_CONFIG_GLOBAL":   os.DevNull,
			"GIT_CONFIG_NOSYSTEM": "1",
			"LC_ALL":              "C",
		} {
			if named[name] != want {
				test.Errorf("%s: %s = %q, want %q", each.name, name, named[name], want)
			}
		}
		// A stale count past this numbering's, and a stale key just past it trusting every repository.
		inherited := []string{
			"GIT_CONFIG_COUNT=9",
			fmt.Sprintf("GIT_CONFIG_KEY_%d=safe.directory", len(each.want)),
			fmt.Sprintf("GIT_CONFIG_VALUE_%d=*", len(each.want)),
		}
		command := GitCommandIn(test.TempDir(), "config", "--list", "--show-scope")
		command.Env = append(append(command.Env, inherited...), environment...)
		output, outputError := command.Output()
		if outputError != nil {
			test.Errorf("%s: git %q: %v", each.name, command.Args, outputError)
			continue
		}
		var read []string
		for line := range strings.Lines(string(output)) {
			if setting, isCommand := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "command\t"); isCommand {
				read = append(read, setting)
			}
		}
		var want []string
		for _, setting := range each.want {
			// git lists a key's section and name in lower case.
			want = append(want, strings.ToLower(setting[0])+"="+setting[1])
		}
		if !slices.Equal(read, want) {
			test.Errorf("%s: git read %q, want %q", each.name, read, want)
		}
	}
	own := os.Environ()
	child := exec.Command("git", "version")
	gitReadOn(child, product, lookup, ownedByRootButJobs)
	if got := values(child.Env); got["GIT_CONFIG_COUNT"] != "5" || got["GIT_CONFIG_KEY_4"] != "safe.directory" ||
		got["GIT_CONFIG_VALUE_4"] != resolvedOf(product) {
		test.Errorf("the child reading the product has %q, want its safe.directory fifth of five", child.Env)
	}
	if after := os.Environ(); !slices.Equal(after, own) {
		test.Errorf("the child's configuration reached the test process's own environment: %q, was %q", after, own)
	}
	unset := exec.Command("git", "version")
	gitReadOn(unset, jobs, lookup, ownedByRootButJobs)
	if unset.Env != nil {
		test.Errorf("a child given a job's own product has %q, want its environment left unset", unset.Env)
	}
	set := exec.Command("git", "version")
	set.Env = []string{"PATH=/bin", "GIT_CONFIG_COUNT=0"}
	gitReadOn(set, jobs, lookup, ownedByRootButJobs)
	if !slices.Equal(set.Env, []string{"PATH=/bin", "GIT_CONFIG_COUNT=0"}) {
		test.Errorf("a child given a job's own product has %q, want its environment as it was", set.Env)
	}
}

// A command run in another directory (CommandIn, GitCommandIn) is told it stands there, as exec.Cmd tells one with no
// Env of its own: its PWD is the directory, however the caller's PWD reads, and a relative directory is made absolute.
// Mutant: in setting Dir alone (the tool reads the caller's PWD).
// Not parallel: test.Setenv and test.Chdir.
func TestACommandRunInADirectoryIsToldItStandsThere(test *testing.T) {
	directory := test.TempDir()
	test.Setenv("PWD", "/somewhere/else")
	test.Setenv("ADAMIC_SANDBOX", "")
	if got, outputError := CommandIn(
		directory,
		"sh",
		"-c",
		`printf %s "$PWD"`,
	).Output(); outputError != nil || string(got) != directory {
		test.Errorf("CommandIn ran with PWD %q (%v), want %q", got, outputError, directory)
	}
	if command := GitCommandIn(
		directory,
		"status",
	); command.Err != nil || command.Dir != directory || !slices.Contains(command.Env, "PWD="+directory) {
		test.Errorf("GitCommandIn's Dir %q and environment %v (%v)", command.Dir, command.Env, command.Err)
	}
	test.Chdir(filepath.Dir(directory))
	if got, outputError := CommandIn(
		filepath.Base(directory),
		"sh",
		"-c",
		`printf %s "$PWD"`,
	).Output(); outputError != nil || string(got) != directory {
		test.Errorf("a relative directory ran with PWD %q (%v), want %q", got, outputError, directory)
	}
}

// A tool's C and C++ compilers are clang and clang++ by name, each with the build's triple (Compilers), when the caller
// names neither, never go's default of gcc from `PATH` (#eehjrv6: 66 units' cgo ran the machine's gcc, as and ld); a
// caller's own compiler is kept, and a request's wins. go itself, under Environment, reports CC as clang with the
// triple. Mutant: Environment leaving CC unset (go reports gcc on Linux, and on a Mac the test's own CC=clang still
// fails the unset check).
// Not parallel: test.Setenv.
func TestAToolsCompilersAreClangUnlessTheCallerNamesOne(test *testing.T) {
	// Empty is unnamed, as go reads it.
	test.Setenv("CC", "")
	test.Setenv("CXX", "")
	environment := values(Environment())
	forC, forCPlusPlus := Compilers(os.Environ())
	if environment["CC"] != forC ||
		environment["CXX"] != forCPlusPlus ||
		!strings.HasPrefix(forC, "clang") ||
		!strings.HasPrefix(forCPlusPlus, "clang++") {
		test.Fatalf(
			"with no compiler named, CC=%q and CXX=%q, want %q and %q",
			environment["CC"],
			environment["CXX"],
			forC,
			forCPlusPlus,
		)
	}
	if output, outputError := Command(
		"go",
		"env",
		"CC",
		"CXX",
	).Output(); outputError != nil || !strings.HasPrefix(string(output), forC+"\n") {
		test.Fatalf("go under Environment reports %q (%v), want CC %q", output, outputError, forC)
	}
	test.Setenv("CC", "/usr/bin/cc")
	if environment := values(Environment("CXX=g++")); environment["CC"] != "/usr/bin/cc" ||
		environment["CXX"] != "g++" {
		test.Fatalf("a caller's CC and a request's CXX: CC=%q, CXX=%q", environment["CC"], environment["CXX"])
	}
}

// A tool keeps its caller's time zone, so a unit's TZ=UTC reaches every tool and none reads the machine's zone file
// (Server's /etc/localtime differed from the house's, Oct 12, and 742 products' read sets held it). Go names its local
// zone UTC when TZ=UTC reaches it and Local when it read the zone file, so the test runs itself as the tool with the
// environment Command gives one (Environment). Mutant: TZ left out of carried.
// Not parallel: test.Setenv.
func TestAToolKeepsItsCallersTimeZone(test *testing.T) {
	if os.Getenv("ADAMIC_TOOLCHAIN_ZONE") == "print" {
		if _, printError := fmt.Print(time.Local.String()); printError != nil {
			test.Fatal(printError)
		}
		return
	}
	test.Setenv("TZ", "UTC")
	command := exec.Command(os.Args[0], "-test.run=^TestAToolKeepsItsCallersTimeZone$")
	command.Env = append(Environment(), "ADAMIC_TOOLCHAIN_ZONE=print")
	output, outputError := command.Output()
	if outputError != nil || !strings.HasPrefix(string(output), "UTC") {
		test.Fatalf(
			"a tool under a caller's TZ=UTC named its zone %q (%v): it read the machine's zone file",
			output,
			outputError,
		)
	}
}
