package buildcache

import (
	"crypto/md5"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"math/rand/v2"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/toolchain"
)

// A rig is a traced Workshop in miniature (#vt46geg): a git checkout of its own as the repository, a build cache, and
// a trace directory the products build under. The trace itself is written by the test, as strace -f would print it,
// so each test says exactly what each build read.
type rig struct {
	root, cache, trace string
	pid                int
	lines              []string
	// before is the tree's state when the run began; empty, the tree is taken as unchanged.
	before string
}

// Not parallel: the rig changes the working directory, repositoryRoot and the build environment.
func newRig(test *testing.T) *rig {
	test.Helper()
	root, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	for name, content := range map[string]string{
		"go.mod":      "module github.com/system-inc/adamic\n\ngo 1.27\n",
		"source/a.c":  "int a;\n",
		"source/b.c":  "int b;\n",
		"include/x.h": "#define X 1\n",
		"notes.txt":   "a note\n",
		"go.sum":      "",
	} {
		write(test, root, name, content)
	}
	gitIn(test, root, "init", "-q")
	gitIn(test, root, "add", ".")
	gitIn(test, root, "commit", "-q", "-m", "tree")
	inRepository(test, root)
	given, _ := cached(test)
	cache, resolveCacheError := filepath.EvalSymlinks(given)
	if resolveCacheError != nil {
		test.Fatal(resolveCacheError)
	}
	test.Setenv("ADAMIC_BUILD_CACHE_DIR", cache)
	trace := filepath.Join(test.TempDir(), fmt.Sprintf("trace-%s", strings.ReplaceAll(test.Name(), "/", "-")))
	if createDirectoryError := os.MkdirAll(trace, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	test.Setenv("ADAMIC_BUILD_TRACE", trace)
	original, originalLean := recipeFor, leanRecipeFor
	recipeFor = func(string, journalEntry) recipe {
		return recipe{entries: []readEntry{{Kind: "content", Path: "go.mod"}}}
	}
	leanRecipeFor = func(string, string, journalEntry) recipe {
		return recipe{entries: []readEntry{{Kind: "content", Path: "go.mod"}}}
	}
	test.Cleanup(func() { recipeFor, leanRecipeFor = original, originalLean })
	return &rig{root: root, cache: cache, trace: trace, pid: os.Getpid()}
}

// linkDeclaredTools links each tool the declared tools directory (ADAMIC_TOOLS) holds into bin, a tools directory a
// test makes to stand a fake tool in, but for a name bin already holds: pointed at that directory, toolchain.Path still
// finds every other tool where it found it before, and a sandbox (ADAMIC_SANDBOX=1) still finds them at all. A name in
// both bin and go/bin is bin's, as Path finds it.
func linkDeclaredTools(test *testing.T, bin string) {
	test.Helper()
	declared := os.Getenv("ADAMIC_TOOLS")
	if declared == "" {
		return
	}
	for _, directory := range []string{filepath.Join(declared, "bin"), filepath.Join(declared, "go", "bin")} {
		// A tools directory without one of these holds nothing there to link.
		entries, readDirectoryError := os.ReadDir(directory)
		if readDirectoryError != nil && !errors.Is(readDirectoryError, os.ErrNotExist) {
			test.Fatal(readDirectoryError)
		}
		for _, entry := range entries {
			link := filepath.Join(bin, entry.Name())
			if _, statError := os.Lstat(link); statError == nil {
				continue
			}
			if symlinkError := os.Symlink(filepath.Join(directory, entry.Name()), link); symlinkError != nil {
				test.Fatal(symlinkError)
			}
		}
	}
}

// gitIn runs git in directory, never starting git's background auto-gc or maintenance: a detached one still writing
// .git/objects when the test ends fails test.TempDir's cleanup (TestVouchingIsALookupAtTheCorpusSize, whose commit of a
// corpus starts one: `.git/objects: directory not empty`).
func gitIn(test *testing.T, directory string, arguments ...string) {
	test.Helper()
	command := toolchain.GitCommand(append([]string{
		"-C",
		directory,
		"-c",
		"user.name=t",
		"-c",
		"user.email=t@t",
		"-c",
		"init.defaultBranch=main",
		"-c",
		"gc.auto=0",
		"-c",
		"maintenance.auto=false",
	}, arguments...)...)
	if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("git %v: %v\n%s", arguments, combinedOutputError, output)
	}
}

// forgetTracked drops what git ls-files said, after a test changes what a repository tracks.
func forgetTracked() {
	repositories.Range(func(key, _ any) bool { repositories.Delete(key); return true })
}

// forgetHeldForLife drops what a process whose tree can't change under it holds for its life (readTree, readProducts),
// as a new process starts with nothing: a runner's in read mode, or a traced one, which every rig's trace makes this
// test process.
func forgetHeldForLife() {
	readTree.Clear()
	readProducts.Clear()
}

func (rig *rig) add(pid int, format string, arguments ...any) {
	rig.lines = append(rig.lines, fmt.Sprintf("%d ", pid)+fmt.Sprintf(format, arguments...))
}

func (rig *rig) path(name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(rig.root, name)
}

func (rig *rig) open(pid int, name string) {
	rig.add(pid, `openat(AT_FDCWD, %q, O_RDONLY|O_CLOEXEC) = 3<%s>`, rig.path(name), rig.path(name))
}

func (rig *rig) write(pid int, name string) {
	rig.add(
		pid,
		`openat(AT_FDCWD, %q, O_WRONLY|O_CREAT|O_TRUNC|O_CLOEXEC, 0644) = 3<%s>`,
		rig.path(name),
		rig.path(name),
	)
}

func (rig *rig) missing(pid int, name string) {
	rig.add(pid, `newfstatat(AT_FDCWD, %q, 0x7ffd5e1c, 0) = -1 ENOENT (No such file or directory)`, rig.path(name))
}

func (rig *rig) list(pid int, name string) {
	rig.add(pid, `getdents64(3<%s>, 0x55d0 /* 4 entries */, 32768) = 112`, rig.path(name))
}

func (rig *rig) marker(pid int, event, id string) {
	rig.add(pid, `access("/adamic-trace/%s/%s", F_OK) = -1 ENOENT (No such file or directory)`, event, id)
}

// built is every build the run journaled, by product name.
func (rig *rig) built(test *testing.T) map[string]journalEntry {
	test.Helper()
	entries, readJournalError := readJournal(rig.trace)
	if readJournalError != nil {
		test.Fatal(readJournalError)
	}
	found := map[string]journalEntry{}
	for _, entry := range entries {
		if entry.Event == "built" {
			found[entry.Name] = entry
		}
	}
	return found
}

// window wraps reads in a build's markers.
func (rig *rig) window(id string, reads func()) {
	rig.marker(rig.pid, "build-begin", id)
	reads()
	rig.marker(rig.pid, "build-end", id)
}

func (rig *rig) settle(test *testing.T) Settlement {
	test.Helper()
	test.Chdir(rig.root)
	before := rig.before
	if before == "" {
		var treeStateError error
		if before, treeStateError = TreeState(); treeStateError != nil {
			test.Fatal(treeStateError)
		}
	}
	settlement, settleError := Settle(rig.trace, strings.NewReader(strings.Join(rig.lines, "\n")+"\n"), before, "")
	if settleError != nil {
		test.Fatal(settleError)
	}
	rig.lines = nil
	return settlement
}

func building(content string) func(directory string) error {
	return func(directory string) error {
		return os.WriteFile(filepath.Join(directory, "product"), []byte(content), 0o644)
	}
}

// reading looks a product up as a runner does: from the read sets in the cache, never building, in a process of its
// own, holding nothing an earlier lookup read (a test changes the tree between them, which a runner's never does).
func reading(test *testing.T, inputs Inputs) (string, error) {
	test.Helper()
	forgetHeldForLife()
	test.Setenv("ADAMIC_BUILD_CACHE", "read")
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	defer test.Setenv("ADAMIC_BUILD_CACHE", "")
	return Get(inputs, func(string) error { test.Fatal("read mode called the build"); return nil })
}

var port = Inputs{
	Name:      "port",
	Files:     []string{"source", "include"},
	Flags:     []string{"-DADAMIC"},
	Toolchain: []string{"clang 20.1.8"},
}

// A traced build is keyed by what it read: a change to a file it read misses, a change to one it didn't hits, and the
// declared Files are held against the reads, not used as the key.
// Not parallel: newRig.
func TestATracedBuildIsKeyedByWhatItRead(test *testing.T) {
	rig := newRig(test)
	pending := Product(test, port, building("built"))
	if !strings.Contains(pending, filepath.Join("pending", filepath.Base(rig.trace))) {
		test.Fatalf("a traced build placed its product at %s before it was settled", pending)
	}
	build := rig.built(test)["port"]
	rig.window(build.Build, func() {
		rig.open(rig.pid, "source/a.c")
		rig.list(rig.pid, "source")
		rig.missing(rig.pid, "include/missing.h")
	})
	settlement := rig.settle(test)
	if len(settlement.Settled) != 1 || len(settlement.Refused) != 0 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	if !strings.Contains(settlement.Settled[0], "declared Files: 0 reads undeclared, 1 declared unread") {
		test.Fatalf("the drift isn't reported: %s", settlement.Settled[0])
	}
	if _, statError := os.Stat(pending); statError == nil {
		test.Fatal("the pending product stayed after it was settled")
	}
	file, loadReadsError := loadReads(rig.cache, build.NameKey)
	if loadReadsError != nil || len(file.Sets) != 1 {
		test.Fatalf("read sets: %+v, %v", file, loadReadsError)
	}
	var kinds []string
	for _, entry := range file.Sets[0].Entries {
		kinds = append(kinds, entry.Kind+" "+entry.Path)
	}
	if want := []string{
		"settings binary",
		"content go.mod",
		"exists include/missing.h",
		"listing source",
		"content source/a.c",
	}; !slices.Equal(kinds, want) {
		test.Fatalf("the read set is %q, want %q", kinds, want)
	}
	product, readingError := reading(test, port)
	if readingError != nil || product != filepath.Join(rig.cache, file.Sets[0].Key) {
		test.Fatalf("a runner found %q, %v; want %s", product, readingError, file.Sets[0].Key)
	}
	if content, readError := os.ReadFile(
		filepath.Join(product, "product"),
	); readError != nil || string(content) != "built" {
		test.Fatalf("the product reads %q, %v", content, readError)
	}
	// Outside the read set: a tracked file nobody read, one the build listed but never opened, an untracked file where
	// the build looked and missed. Each is a hit.
	for _, change := range []func(){
		func() { write(test, rig.root, "notes.txt", "another note\n") },
		func() { write(test, rig.root, "source/b.c", "int b2;\n") },
		func() { write(test, rig.root, "include/x.h", "#define X 2\n") },
		func() { write(test, rig.root, "include/missing.h", "untracked\n") },
	} {
		change()
		if found, readingError := reading(test, port); readingError != nil || found != product {
			test.Fatalf("a change outside the read set missed: %q, %v", found, readingError)
		}
	}
	// Inside it: the content of a file it read, a name in a directory it listed, a tracked file where it missed.
	for _, change := range []struct {
		name, named string
		change      func()
	}{
		{"content", "content source/a.c", func() { write(test, rig.root, "source/a.c", "int a2;\n") }},
		{
			"listing",
			"listing source",
			func() { write(test, rig.root, "source/c.c", ""); gitIn(test, rig.root, "add", "source/c.c") },
		},
		{"absent", "exists include/missing.h", func() {
			write(test, rig.root, "include/missing.h", "now tracked\n")
			gitIn(test, rig.root, "add", "include/missing.h")
		}},
	} {
		gitIn(test, rig.root, "reset", "-q", "--hard")
		gitIn(test, rig.root, "clean", "-q", "-f", "-d")
		forgetTracked()
		if found, readingError := reading(test, port); readingError != nil || found != product {
			test.Fatalf("%s: the tree before the change missed: %q, %v", change.name, found, readingError)
		}
		change.change()
		forgetTracked()
		_, readingError := reading(test, port)
		if !errors.Is(readingError, ErrNotBuilt) || !strings.Contains(readingError.Error(), change.named) {
			test.Fatalf(
				"%s: a change in the read set read as %v; want a miss naming %q",
				change.name,
				readingError,
				change.named,
			)
		}
	}
}

// A build that read something no key can name is refused, named, and neither placed nor recorded; the same build with
// only nameable reads is settled and recorded, so the refusal is what stops it. Neither writes to the store.
// Not parallel: newRig.
func TestAReadNoKeyCanNameIsRefused(test *testing.T) {
	home, homeDirectoryError := os.UserHomeDir()
	if homeDirectoryError != nil {
		test.Fatal(homeDirectoryError)
	}
	elsewhere := filepath.Join(home, ".adamic-not-keyable")
	for name, plant := range map[string]struct {
		reason string
		read   func(rig *rig)
	}{
		"untracked": {
			"untracked: scratch.txt",
			func(rig *rig) { write(test, rig.root, "scratch.txt", "x"); rig.open(rig.pid, "scratch.txt") },
		},
		".git":         {"git: .git/HEAD", func(rig *rig) { rig.open(rig.pid, ".git/HEAD") }},
		"home":         {"home: " + elsewhere, func(rig *rig) { rig.open(rig.pid, elsewhere) }},
		"a tree write": {"tree write: source/a.c", func(rig *rig) { rig.write(rig.pid, "source/a.c") }},
		"temp not made": {
			"temp not made by this run",
			func(rig *rig) { rig.open(rig.pid, "/tmp/adamic-left-by-someone") },
		},
		"another place": {"other: /opt/elsewhere/lib.h", func(rig *rig) { rig.open(rig.pid, "/opt/elsewhere/lib.h") }},
		"an unknown product": {
			"unknown product",
			func(rig *rig) { rig.open(rig.pid, filepath.Join(rig.cache, strings.Repeat("ab", 32), "main.ts")) },
		},
		"a local product": {
			"local product",
			func(rig *rig) { rig.open(rig.pid, filepath.Join(rig.cache, "local", strings.Repeat("cd", 32), "x")) },
		},
		"nothing": {"", func(rig *rig) {
			// The nameable build reads nothing beyond source/a.c, which every build here reads.
		}},
	} {
		// Not parallel: newRig changes the working directory (test.Chdir), repositoryRoot and the
		// build environment, and the row points ADAMIC_BUILD_STORE at its own server through test.Setenv.
		test.Run(name, func(test *testing.T) {
			rig := newRig(test)
			store := &fakeStore{objects: map[string][]byte{}}
			server := httptest.NewServer(store)
			test.Cleanup(server.Close)
			test.Setenv("ADAMIC_BUILD_STORE", "traced="+server.URL)
			pending := Product(test, port, building("built"))
			build := rig.built(test)["port"]
			rig.window(build.Build, func() {
				rig.open(rig.pid, "source/a.c")
				plant.read(rig)
			})
			settlement := rig.settle(test)
			if plant.reason == "" {
				file, loadReadsError := loadReads(rig.cache, build.NameKey)
				if loadReadsError != nil {
					test.Fatal(loadReadsError)
				}
				if len(settlement.Settled) != 1 || len(file.Sets) != 1 || len(store.writes) != 0 {
					test.Fatalf(
						"a nameable build: settled %q, refused %q, read sets %+v, wrote %q",
						settlement.Settled,
						settlement.Refused,
						file.Sets,
						store.writes,
					)
				}
				return
			}
			if len(settlement.Refused) != 1 ||
				!strings.Contains(settlement.Refused[0], plant.reason) ||
				len(settlement.Settled) != 0 {
				test.Fatalf(
					"settled %q, refused %q; want a refusal naming %q",
					settlement.Settled,
					settlement.Refused,
					plant.reason,
				)
			}
			if len(store.writes) != 0 {
				test.Fatalf("a refused build wrote to the store: %q", store.writes)
			}
			if _, statError := os.Stat(pending); statError == nil {
				test.Fatal("a refused product stayed in the cache")
			}
			file, loadReadsError := loadReads(rig.cache, build.NameKey)
			if loadReadsError != nil {
				test.Fatal(loadReadsError)
			}
			if len(file.Sets) != 0 {
				test.Fatalf("a refused build recorded a read set: %+v", file.Sets)
			}
			entries, readDirectoryError := os.ReadDir(rig.cache)
			if readDirectoryError != nil {
				test.Fatal(readDirectoryError)
			}
			for _, entry := range entries {
				if isKey(entry.Name()) {
					test.Fatalf("a refused build placed %s", entry.Name())
				}
			}
		})
	}
}

// typescript-go's osvfs stats its own executable with every letter's case swapped as it starts, in every process that
// links it (Workshop, Oct 10: all 19 product-test packages were refused for it): that lookup is the file system's case
// sensitivity, keyed as each machine answers it, never refused as a path outside every place. A path in another case
// that no program of the run was is still the path it names. Mutants: caseProbe always false; record not filling ran
// (the program the build made and ran is refused); caseProbe not reading the journal's executables; caseSensitivity a
// constant.
// Not parallel: newRig.
func TestTheFileSystemsCaseProbeIsKeyedNotRefused(test *testing.T) {
	rig := newRig(test)
	// A process journals itself once, into the one trace it runs under; this rig's trace is this process's now.
	journalProcess = sync.Once{}
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	executable, executableError := os.Executable()
	if executableError != nil {
		test.Fatal(executableError)
	}
	directory, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	program := filepath.Join(directory, "oracle")
	rig.window(build.Build, func() {
		rig.open(rig.pid, "source/a.c")
		rig.missing(rig.pid, swapCase(executable))
		rig.write(rig.pid, program)
		rig.add(rig.pid, `execve(%q, [%q], 0x7ffd5e1c /* 3 vars */) = 0`, program, program)
		rig.missing(rig.pid, swapCase(program))
	})
	settlement := rig.settle(test)
	if len(settlement.Settled) != 1 || len(settlement.Refused) != 0 {
		test.Fatalf(
			"a build whose programs asked the file system's case: settled %q, refused %q",
			settlement.Settled,
			settlement.Refused,
		)
	}
	file, loadReadsError := loadReads(rig.cache, build.NameKey)
	if loadReadsError != nil || len(file.Sets) != 1 || !slices.ContainsFunc(
		file.Sets[0].Entries,
		func(entry readEntry) bool { return entry.Kind == "filesystem" && entry.Path == "case" },
	) {
		test.Fatalf("the read set doesn't name the file system's case: %+v, %v", file.Sets, loadReadsError)
	}
	if found, readingError := reading(
		test,
		port,
	); readingError != nil || found != filepath.Join(rig.cache, file.Sets[0].Key) {
		test.Fatalf("a runner on the same machine found %q, %v", found, readingError)
	}

	rig = newRig(test)
	Product(test, port, building("built"))
	build = rig.built(test)["port"]
	elsewhere := strings.ToUpper("/opt/elsewhere/lib.h")
	rig.window(build.Build, func() { rig.missing(rig.pid, elsewhere) })
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf(
			"a path in another case that nothing ran: settled %q, refused %q",
			settlement.Settled,
			settlement.Refused,
		)
	}
	elsewhereFile, loadReadsError := loadReads(rig.cache, build.NameKey)
	if loadReadsError != nil {
		test.Fatal(loadReadsError)
	}
	if len(elsewhereFile.Sets) != 1 ||
		!slices.Contains(sortedEntries(elsewhereFile.Sets[0].Entries), readEntry{Kind: "absolute", Path: elsewhere}) ||
		slices.ContainsFunc(
			elsewhereFile.Sets[0].Entries,
			func(entry readEntry) bool { return entry.Kind == "filesystem" },
		) {
		test.Fatalf("a path in another case that nothing ran isn't the path it names: %+v", elsewhereFile.Sets)
	}

	// The value is the file system's own answer: a file made here, asked for in the other case.
	probe := filepath.Join(directory, "Probe")
	write(test, directory, "Probe", "")
	want := "sensitive"
	if _, statError := os.Stat(swapCase(probe)); statError == nil {
		want = "insensitive"
	}
	if got := caseSensitivity(); got != want {
		test.Fatalf("the file system's case reads %q; a file made here says %q", got, want)
	}
	for _, entry := range file.Sets[0].Entries {
		if entry.Kind == "filesystem" && entry.Value != shortValue(want) {
			test.Fatalf(
				"the read set recorded the file system's case as %s, not %q (%s)",
				entry.Value,
				want,
				shortValue(want),
			)
		}
	}
}

// Every go command reads and counts into Go's telemetry in the home directory as it runs, and `GOENV=off` doesn't stop
// it (Workshop, Oct 10: every product was refused for ~/.config/go/telemetry/local/weekends). It is go's bookkeeping,
// as its build cache is: no entry, never a refusal. Content elsewhere in the home directory is still refused. Mutants:
// the telemetry directory not classed; the walk down to it not classed (its lookups keyed as home entries).
// Not parallel: newRig.
func TestGosTelemetryIsGosOwnBookkeeping(test *testing.T) {
	configuration, configurationDirectoryError := os.UserConfigDir()
	if configurationDirectoryError != nil {
		test.Skip("no configuration directory here:", configurationDirectoryError)
	}
	telemetry := filepath.Join(configuration, "go", "telemetry")
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() {
		rig.open(rig.pid, "source/a.c")
		rig.missing(rig.pid, filepath.Join(configuration, "go"))
		rig.open(rig.pid, filepath.Join(telemetry, "local", "weekends"))
		rig.write(rig.pid, filepath.Join(telemetry, "local", "go@go1.27.1-go1.27.1-linux-amd64-2026-10-11.v1.count"))
	})
	settlement := rig.settle(test)
	if len(settlement.Settled) != 1 || len(settlement.Refused) != 0 {
		test.Fatalf(
			"a build whose go read its telemetry: settled %q, refused %q",
			settlement.Settled,
			settlement.Refused,
		)
	}
	file, loadReadsError := loadReads(rig.cache, build.NameKey)
	if loadReadsError != nil || len(file.Sets) != 1 {
		test.Fatalf("read sets: %+v, %v", file, loadReadsError)
	}
	for _, entry := range file.Sets[0].Entries {
		if entry.Kind == "home" {
			test.Fatalf("go's telemetry keyed the product: %+v", entry)
		}
	}
	rig = newRig(test)
	Product(test, port, building("built"))
	build = rig.built(test)["port"]
	beside := filepath.Join(configuration, "go", "env")
	rig.window(build.Build, func() { rig.open(rig.pid, beside) })
	if settlement := rig.settle(
		test,
	); len(settlement.Refused) != 1 || !strings.Contains(settlement.Refused[0], beside) {
		test.Fatalf(
			"a configuration file beside the telemetry: settled %q, refused %q",
			settlement.Settled,
			settlement.Refused,
		)
	}
}

// Three reads Workshop's native products made that no class held (Oct 11, TestProduct_ExpressionsNative000 under
// cmd/traced): a lookup of a path outside every place (the module resolver's /adamic-prelude/package.json, clang's
// /opt/rh), keyed by whether and as what it exists; clang run through a link to the tools directory (~/.adamic-tools),
// keyed as the tool it resolves to; and go's os.RemoveAll opening the temporary directory without O_DIRECTORY, a
// directory with no content to read. Reading what a path outside every place holds is still refused. Mutants: looked
// paths outside every place refused; links not resolved; a temporary directory's open read as content.
// Not parallel: newRig.
func TestWhatABuildOnlyLooksForOrRunsThroughALinkIsKeyed(test *testing.T) {
	tools, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	write(test, tools, "bin/clang", "#!/bin/sh\necho clang version 20.1.8\n")
	if changeModeError := os.Chmod(filepath.Join(tools, "bin", "clang"), 0o755); changeModeError != nil {
		test.Fatal(changeModeError)
	}
	// The rig's git, and the key's, are toolchain's, found where they were before this tools directory took over.
	linkDeclaredTools(test, filepath.Join(tools, "bin"))
	test.Setenv("ADAMIC_TOOLS", tools)
	scratch, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	dotted := filepath.Join(scratch, ".adamic-tools")
	if symlinkError := os.Symlink(tools, dotted); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() {
		rig.open(rig.pid, "source/a.c")
		rig.missing(rig.pid, "/adamic-prelude/package.json")
		rig.missing(rig.pid, "/opt/rh")
		rig.add(
			rig.pid,
			`execve(%q, [%q], 0x7ffd5e1c /* 3 vars */) = 0`,
			filepath.Join(dotted, "bin", "clang"),
			"clang",
		)
		rig.add(rig.pid, `openat(AT_FDCWD, %q, O_RDONLY|O_CLOEXEC) = 8<%s>`, scratch, scratch)
	})
	settlement := rig.settle(test)
	if len(settlement.Settled) != 1 || len(settlement.Refused) != 0 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	file, loadReadsError := loadReads(rig.cache, build.NameKey)
	if loadReadsError != nil || len(file.Sets) != 1 {
		test.Fatalf("read sets: %+v, %v", file, loadReadsError)
	}
	for _, want := range []readEntry{
		{Kind: "absolute", Path: "/adamic-prelude/package.json"},
		{Kind: "absolute", Path: "/opt/rh"},
		{Kind: "tool", Path: "bin/clang"},
	} {
		if !slices.Contains(sortedEntries(file.Sets[0].Entries), want) {
			test.Fatalf("the read set doesn't hold %+v: %+v", want, file.Sets[0].Entries)
		}
	}
	if found, readingError := reading(
		test,
		port,
	); readingError != nil || found != filepath.Join(rig.cache, file.Sets[0].Key) {
		test.Fatalf("a runner on the same machine found %q, %v", found, readingError)
	}

	rig = newRig(test)
	Product(test, port, building("built"))
	build = rig.built(test)["port"]
	rig.window(build.Build, func() { rig.open(rig.pid, "/opt/elsewhere/lib.h") })
	if settlement := rig.settle(
		test,
	); len(settlement.Refused) != 1 || !strings.Contains(settlement.Refused[0], "other: /opt/elsewhere/lib.h") {
		test.Fatalf("content outside every place: settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
}

// The native runtime cache holds each compiled runtime under the address of everything its compile read
// (internal/native's runtimeKey, system headers included), as Go's build cache does, so a native build reading a
// runtime's headers and archive there is keyed by nothing more (Workshop, Oct 11: typescript-parser-native was refused
// for ~/.cache/adamic/runtime/<key>/adamic.h). Content elsewhere in the user cache directory is still refused.
// Mutants: the runtime cache not classed; the walk down to it not classed.
// Not parallel: newRig.
func TestTheNativeRuntimeCacheIsAddressedByWhatItsCompileRead(test *testing.T) {
	user, cacheDirectoryError := os.UserCacheDir()
	if cacheDirectoryError != nil {
		test.Skip("no user cache directory here:", cacheDirectoryError)
	}
	runtimes := filepath.Join(user, "adamic", "runtime")
	runtime := filepath.Join(runtimes, strings.Repeat("ab", 32))
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() {
		rig.open(rig.pid, "source/a.c")
		rig.missing(rig.pid, filepath.Join(user, "adamic"))
		rig.open(rig.pid, filepath.Join(runtime, "adamic.h"))
		rig.open(rig.pid, filepath.Join(runtime, "runtime.a"))
	})
	settlement := rig.settle(test)
	if len(settlement.Settled) != 1 || len(settlement.Refused) != 0 {
		test.Fatalf(
			"a native build reading its runtime: settled %q, refused %q",
			settlement.Settled,
			settlement.Refused,
		)
	}
	file, loadReadsError := loadReads(rig.cache, build.NameKey)
	if loadReadsError != nil || len(file.Sets) != 1 {
		test.Fatalf("read sets: %+v, %v", file, loadReadsError)
	}
	for _, entry := range file.Sets[0].Entries {
		if entry.Kind == "home" || entry.Kind == "absolute" {
			test.Fatalf("the runtime cache keyed the product: %+v", entry)
		}
	}
	rig = newRig(test)
	Product(test, port, building("built"))
	build = rig.built(test)["port"]
	beside := filepath.Join(user, "adamic", "elsewhere", "x.h")
	rig.window(build.Build, func() { rig.open(rig.pid, beside) })
	if settlement := rig.settle(
		test,
	); len(settlement.Refused) != 1 || !strings.Contains(settlement.Refused[0], beside) {
		test.Fatalf("content beside the runtime cache: settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
}

// A build whose markers aren't both in the trace is a lost trace: refused, and so is every build of a trace that
// holds a process it never placed under a parent.
// Not parallel: newRig.
func TestALostTraceRefuses(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.marker(rig.pid, "build-begin", build.Build)
	rig.open(rig.pid, "source/a.c")
	if settlement := rig.settle(
		test,
	); len(settlement.Refused) != 1 || !strings.Contains(settlement.Refused[0], "lost trace") {
		test.Fatalf("a build that never ended: settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	rig = newRig(test)
	Product(test, port, building("built"))
	build = rig.built(test)["port"]
	rig.window(build.Build, func() {
		rig.open(rig.pid, "source/a.c")
		rig.open(rig.pid+77, "include/x.h")
	})
	if settlement := rig.settle(
		test,
	); len(settlement.Refused) != 1 || !strings.Contains(settlement.Refused[0], "never placed under a parent") {
		test.Fatalf("a process with no parent: settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
}

// What a key reads is the key's: a thread between key-begin and key-end, and the processes it starts, can read .git
// (git ls-files) without the build being refused, and their reads never enter the read set. A child process the build
// starts is the build's, even when its calls print before its parent's fork returns, and so is a thread's.
// Not parallel: newRig.
func TestReadsAreTheBuildsOrTheKeys(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	keyer, git, compiler, thread, server := rig.pid+1, rig.pid+2, rig.pid+3, rig.pid+4, rig.pid+5
	rig.add(
		rig.pid,
		`clone(child_stack=0x7f, flags=CLONE_VM|CLONE_FS|CLONE_FILES|CLONE_SIGHAND|CLONE_THREAD|CLONE_SYSVSEM) = %d`,
		keyer,
	)
	rig.marker(keyer, "key-begin", "-")
	rig.open(keyer, ".git/index")
	rig.open(keyer, "notes.txt")
	rig.add(
		keyer,
		`clone3({flags=CLONE_VM|CLONE_VFORK, exit_signal=SIGCHLD, stack=0x7f, stack_size=0x9000}, 88) = %d`,
		git,
	)
	rig.open(git, ".git/HEAD")
	rig.add(git, "+++ exited with 0 +++")
	rig.marker(keyer, "key-end", "-")
	rig.window(build.Build, func() {
		rig.add(
			rig.pid,
			`clone3({flags=CLONE_VM|CLONE_VFORK, exit_signal=SIGCHLD, stack=0x7f, stack_size=0x9000}, 88 <unfinished ...>`,
		)
		rig.open(compiler, "include/x.h")
		rig.add(rig.pid, `<... clone3 resumed>) = %d`, compiler)
		rig.add(compiler, `openat(AT_FDCWD<%s>, "source/a.c", O_RDONLY) = 3<%s>`, rig.root, rig.path("source/a.c"))
		rig.add(compiler, "+++ exited with 0 +++")
		rig.add(rig.pid, `clone(child_stack=0x7f, flags=CLONE_VM|CLONE_THREAD) = %d`, thread)
		rig.open(thread, "source/b.c")
		// A process the build started that is still running when the build ends (a server it talks to).
		rig.add(rig.pid, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, server)
		rig.open(server, "go.sum")
	})
	settlement := rig.settle(test)
	if len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	file, loadReadsError := loadReads(rig.cache, build.NameKey)
	if loadReadsError != nil {
		test.Fatal(loadReadsError)
	}
	var paths []string
	for _, entry := range file.Sets[0].Entries {
		paths = append(paths, entry.Path)
	}
	if want := []string{
		"binary",
		"go.mod",
		"go.sum",
		"include/x.h",
		"source/a.c",
		"source/b.c",
	}; !slices.Equal(paths, want) {
		test.Fatalf("the read set holds %q, want %q (the child's and the thread's reads, never the key's)", paths, want)
	}
}

// A product that reads another is keyed by that product's key on the same tree: a change the other product read
// misses both, though the reader never read the changed file itself.
// Not parallel: newRig.
func TestAProductReadingAnotherIsKeyedByItsKey(test *testing.T) {
	rig := newRig(test)
	header := Inputs{Name: "header", Files: []string{"include"}}
	headerProduct := Product(test, header, building("header"))
	Product(test, port, func(directory string) error {
		content, readError := os.ReadFile(filepath.Join(headerProduct, "product"))
		if readError != nil {
			return readError
		}
		return os.WriteFile(filepath.Join(directory, "product"), append(content, " and port"...), 0o644)
	})
	built := rig.built(test)
	// header is built in port's own process, which writes header's product and then reads it: a product is an input
	// whoever wrote it.
	rig.window(built["header"].Build, func() {
		rig.open(rig.pid, "include/x.h")
		rig.write(rig.pid, filepath.Join(headerProduct, "product"))
	})
	rig.window(built["port"].Build, func() {
		rig.open(rig.pid, filepath.Join(headerProduct, "product"))
		rig.open(rig.pid, "source/a.c")
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 2 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	file, loadReadsError := loadReads(rig.cache, built["port"].NameKey)
	if loadReadsError != nil {
		test.Fatal(loadReadsError)
	}
	if !slices.ContainsFunc(
		file.Sets[0].Entries,
		func(entry readEntry) bool { return entry.Kind == "product" && entry.Path == built["header"].NameKey },
	) {
		test.Fatalf("port's read set doesn't name header's product: %+v", file.Sets[0].Entries)
	}
	if _, readingError := reading(test, port); readingError != nil {
		test.Fatalf("port before the change: %v", readingError)
	}
	write(test, rig.root, "include/x.h", "#define X 2\n")
	_, readingError := reading(test, port)
	if !errors.Is(readingError, ErrNotBuilt) ||
		!strings.Contains(readingError.Error(), "reads product "+built["header"].NameKey[:12]) {
		test.Fatalf("a change header read left port %v", readingError)
	}
	// header rebuilt on the new tree has a new key, so port, built from the old header, still misses.
	rig.retrace(test, "header")
	Product(test, header, building("header 2"))
	rig.window(rig.built(test)["header"].Build, func() { rig.open(rig.pid, "include/x.h") })
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("header's rebuild: settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	if _, readingError := reading(test, header); readingError != nil {
		test.Fatalf("header after its rebuild: %v", readingError)
	}
	if _, readingError = reading(
		test,
		port,
	); !errors.Is(readingError, ErrNotBuilt) ||
		!strings.Contains(readingError.Error(), "product "+built["header"].NameKey) {
		test.Fatalf("port, built from the old header, read as %v", readingError)
	}
}

// Away from a trace a product is built as before, for this machine alone: keyed by its declared Files and never found
// by a runner's read mode. Only Workshop's tree builder, ADAMIC_BUILD_STORE=traced, refuses to build outside a trace.
// Not parallel: newRig.
func TestAnUntracedMachineBuildsOnlyForItself(test *testing.T) {
	newRig(test)
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	for _, setting := range []string{"", "off", "http://127.0.0.1:1"} {
		test.Setenv("ADAMIC_BUILD_STORE", setting)
		test.Setenv("ADAMIC_BUILD_CACHE_DIR", test.TempDir())
		local := Product(test, port, building("local"))
		if !strings.Contains(local, string(filepath.Separator)+"local"+string(filepath.Separator)) {
			test.Fatalf("ADAMIC_BUILD_STORE=%q: a local build is at %s", setting, local)
		}
		never := func(string) error { test.Fatal("a local product was built twice"); return nil }
		if again := Product(test, port, never); again != local {
			test.Fatalf("a local hit found %s, want %s", again, local)
		}
		if _, readingError := reading(
			test,
			port,
		); !errors.Is(readingError, ErrNotBuilt) || !strings.Contains(readingError.Error(), "no traced build") {
			test.Fatalf("read mode found a local product: %v", readingError)
		}
	}
	test.Setenv("ADAMIC_BUILD_STORE", "traced=http://127.0.0.1:1")
	test.Setenv("ADAMIC_BUILD_CACHE_DIR", test.TempDir())
	if _, getError := Get(
		port,
		func(string) error { test.Fatal("the tree builder built untraced"); return nil },
	); !errors.Is(getError, ErrUntraced) {
		test.Fatalf("the tree builder outside a trace: %v, want ErrUntraced", getError)
	}
}

// The recipe is the binary's linked packages: this test binary's own package by its files, test files included, and
// listing, a dependency by the files compiled into the binary and never its test files (#c2chyab), its module's
// go.mod and go.sum; a binary that names no package can't be keyed. Mutant: every package's test files taken.
// Not parallel: go list runs in the repository.
func TestTheRecipeIsTheBinarysLinkedPackages(test *testing.T) {
	root := repositoryRootForTest(test)
	found := recipeOf(root, journalEntry{Package: "github.com/system-inc/adamic/internal/buildcache.test"})
	if found.reason != "" {
		test.Fatal(found.reason)
	}
	for _, want := range []readEntry{
		{Kind: "content", Path: "internal/buildcache/reads.go"},
		{Kind: "content", Path: "internal/buildcache/precise_test.go"},
		{Kind: "listing", Path: "internal/buildcache"},
		{Kind: "content", Path: "go.mod"},
		{Kind: "content", Path: "internal/toolchain/toolchain.go"},
	} {
		if !slices.Contains(found.entries, want) {
			test.Errorf("the recipe lacks %+v", want)
		}
	}
	if testFile := (readEntry{
		Kind: "content",
		Path: "internal/toolchain/toolchain_test.go",
	}); slices.Contains(found.entries, testFile) {
		test.Errorf("the recipe holds a dependency's test file, %s, which the binary never compiled", testFile.Path)
	}
	for _, unknown := range []string{"", "command-line-arguments"} {
		if refused := recipeOf(root, journalEntry{Package: unknown}); refused.reason == "" {
			test.Errorf("a binary built from %q has a recipe", unknown)
		}
	}
}

// The recipe is the same wherever Go's build cache sits (#pqq9z5q): go list -test names the test main it generated by
// its absolute place in that cache, which is go's, made from the test files the recipe keys, never a tree path. Joined
// to the package's directory it was one (`internal/buildcache/<GOCACHE>/…-d`, valued absent), so every product a
// builder settled keyed its Go cache's location: 1,271 of 1,271 in Server's comparison against Workshop. Mutant: the
// absolute name joined to the package's directory again.
// Not parallel: go list runs in the repository, under `GOCACHE` set through test.Setenv.
func TestTheRecipeIsTheSameWhereverGosBuildCacheSits(test *testing.T) {
	root := repositoryRootForTest(test)
	var recipes [][]readEntry
	caches := []string{test.TempDir(), filepath.Join(test.TempDir(), "elsewhere", "gocache")}
	for _, cache := range caches {
		test.Setenv("GOCACHE", cache)
		found := recipeOf(root, journalEntry{Package: "github.com/system-inc/adamic/internal/buildcache.test"})
		if found.reason != "" {
			test.Fatal(found.reason)
		}
		for _, entry := range found.entries {
			for _, place := range caches {
				for _, spelling := range variants(place) {
					if strings.Contains(entry.Path, strings.TrimPrefix(filepath.ToSlash(spelling), "/")) {
						test.Errorf("the recipe under GOCACHE=%s names a Go cache's place: %+v", cache, entry)
					}
				}
			}
		}
		recipes = append(recipes, sortedEntries(found.entries))
	}
	if !slices.Equal(recipes[0], recipes[1]) {
		test.Fatalf(
			"one binary's recipe under two GOCACHE places: %d and %d entries, differing",
			len(recipes[0]),
			len(recipes[1]),
		)
	}
}

// retrace starts another traced run in the same rig: a new trace directory, as cmd/traced makes for each run.
func (rig *rig) retrace(test *testing.T, name string) {
	test.Helper()
	rig.trace = filepath.Join(filepath.Dir(rig.trace), filepath.Base(rig.trace)+"-"+name)
	if createDirectoryError := os.MkdirAll(rig.trace, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	test.Setenv("ADAMIC_BUILD_TRACE", rig.trace)
	test.Setenv("ADAMIC_BUILD_CACHE", "")
}

func (rig *rig) entries(test *testing.T, nameKey string) []string {
	test.Helper()
	file, loadReadsError := loadReads(rig.cache, nameKey)
	if loadReadsError != nil || len(file.Sets) == 0 {
		test.Fatalf("no read set for %s: %v", nameKey[:12], loadReadsError)
	}
	var found []string
	for _, entry := range file.Sets[0].Entries {
		found = append(found, entry.Kind+" "+entry.Path)
	}
	return found
}

// A read through a symbolic link reads the link (where it points) and what it resolves to, by the descriptor's
// resolved path; a symbolic link to a directory keys as a link, never as absent; a link out of the tree is classed as
// where it lands.
// Not parallel: newRig.
func TestAReadThroughASymbolicLinkKeysTheLinkAndItsTarget(test *testing.T) {
	rig := newRig(test)
	if symlinkError := os.Symlink("source/a.c", filepath.Join(rig.root, "alias.c")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	if symlinkError := os.Symlink("source", filepath.Join(rig.root, "lib")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	gitIn(test, rig.root, "add", "alias.c", "lib")
	gitIn(test, rig.root, "commit", "-q", "-m", "links")
	forgetTracked()
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() {
		rig.add(
			rig.pid,
			`openat(AT_FDCWD, %q, O_RDONLY|O_CLOEXEC) = 3<%s>`,
			rig.path("alias.c"),
			rig.path("source/a.c"),
		)
		rig.add(
			rig.pid,
			`openat(AT_FDCWD, %q, O_RDONLY|O_DIRECTORY|O_CLOEXEC) = 3<%s>`,
			rig.path("lib"),
			rig.path("source"),
		)
		rig.list(rig.pid, "source")
		rig.add(rig.pid, `newfstatat(AT_FDCWD, %q, {st_mode=S_IFREG|0644, st_size=7, ...}, 0) = 0`, rig.path("lib/b.c"))
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	got := rig.entries(test, build.NameKey)
	for _, want := range []string{
		"link alias.c",
		"link lib",
		"content source/a.c",
		"exists source/b.c",
		"listing source",
	} {
		if !slices.Contains(got, want) {
			test.Fatalf("the read set %q lacks %q", got, want)
		}
	}
	if value, treeEntryValueError := treeEntryValue(
		rig.root,
		rig.cache,
		readEntry{Kind: "link", Path: "lib"},
	); treeEntryValueError != nil || value != "link source" {
		test.Fatalf("a symbolic link to a directory values %q, %v", value, treeEntryValueError)
	}
	write(test, rig.root, "source/a.c", "int a2;\n")
	if _, readingError := reading(
		test,
		port,
	); !errors.Is(readingError, ErrNotBuilt) || !strings.Contains(readingError.Error(), "content source/a.c") {
		test.Fatalf("a changed link target read as %v", readingError)
	}
	gitIn(test, rig.root, "checkout", "-q", "--", "source/a.c")
	if removeError := os.Remove(filepath.Join(rig.root, "alias.c")); removeError != nil {
		test.Fatal(removeError)
	}
	if symlinkError := os.Symlink("source/b.c", filepath.Join(rig.root, "alias.c")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	if _, readingError := reading(
		test,
		port,
	); !errors.Is(readingError, ErrNotBuilt) || !strings.Contains(readingError.Error(), "link alias.c") {
		test.Fatalf("a repointed link read as %v", readingError)
	}

	// A link out of the tree lands where no key can name.
	rig.retrace(test, "outward")
	outside := filepath.Join(test.TempDir(), "elsewhere.h")
	write(test, filepath.Dir(outside), "elsewhere.h", "#define Y 1\n")
	if symlinkError := os.Symlink(outside, filepath.Join(rig.root, "outward.h")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	gitIn(test, rig.root, "add", "outward.h")
	gitIn(test, rig.root, "commit", "-q", "-m", "outward")
	forgetTracked()
	other := Inputs{Name: "outward"}
	Product(test, other, building("built"))
	build = rig.built(test)["outward"]
	resolvedOutside, resolveSymlinksError := filepath.EvalSymlinks(outside)
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	rig.window(build.Build, func() {
		rig.add(rig.pid, `openat(AT_FDCWD, %q, O_RDONLY) = 3<%s>`, rig.path("outward.h"), resolvedOutside)
	})
	if settlement := rig.settle(
		test,
	); len(settlement.Refused) != 1 || !strings.Contains(settlement.Refused[0], "temp not made by this run") {
		test.Fatalf("a link out of the tree: settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
}

// An exec of a tracked symbolic link keys the link and the program it runs, by that program's bytes, never the link's
// text alone: execve decodes no path, so the target is found through the tree (#71ncy4d, Node's ask, the tree half of
// Planner's cca6b20e). An edit of the target moves the key; so does a retarget. Mutant that fails it: throughLink
// keeping the link alone.
// Not parallel: newRig.
func TestAnExecOfATrackedLinkKeysTheProgramItRuns(test *testing.T) {
	rig := newRig(test)
	write(test, rig.root, "tools/run.sh", "#!/bin/sh\necho one\n")
	write(test, rig.root, "tools/other.sh", "#!/bin/sh\necho other\n")
	if symlinkError := os.Symlink("run.sh", filepath.Join(rig.root, "tools", "link-to-run")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	gitIn(test, rig.root, "add", "tools")
	gitIn(test, rig.root, "commit", "-q", "-m", "a linked tool")
	forgetTracked()
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() {
		rig.add(rig.pid, `execve(%q, [%q], 0x7ffd5e1c /* 3 vars */) = 0`, rig.path("tools/link-to-run"), "link-to-run")
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	got := rig.entries(test, build.NameKey)
	if !slices.Contains(got, "link tools/link-to-run") || !slices.ContainsFunc(got, func(entry string) bool {
		return strings.HasSuffix(entry, " tools/run.sh") && !strings.HasPrefix(entry, "link ")
	}) {
		test.Fatalf("the read set %q lacks the link or the program it runs", got)
	}
	write(test, rig.root, "tools/run.sh", "#!/bin/sh\necho two\n")
	if _, readingError := reading(
		test,
		port,
	); !errors.Is(readingError, ErrNotBuilt) || !strings.Contains(readingError.Error(), "tools/run.sh") {
		test.Fatalf("an edited program behind the link read as %v", readingError)
	}
	gitIn(test, rig.root, "checkout", "-q", "--", "tools/run.sh")
	if removeError := os.Remove(filepath.Join(rig.root, "tools", "link-to-run")); removeError != nil {
		test.Fatal(removeError)
	}
	if symlinkError := os.Symlink("other.sh", filepath.Join(rig.root, "tools", "link-to-run")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	if _, readingError := reading(
		test,
		port,
	); !errors.Is(readingError, ErrNotBuilt) || !strings.Contains(readingError.Error(), "link tools/link-to-run") {
		test.Fatalf("a repointed link read as %v", readingError)
	}
}

// Each process has its own working directory: a child that changes its own (chdir, or fchdir to a descriptor) reads
// relative paths from there, and its parent's stays where it was.
// Not parallel: newRig.
func TestEachProcessReadsFromItsOwnWorkingDirectory(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	child := rig.pid + 1
	rig.window(build.Build, func() {
		rig.add(rig.pid, `clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD) = %d`, child)
		rig.add(child, `chdir(%q) = 0`, rig.path("source"))
		rig.add(child, `openat(AT_FDCWD, "a.c", O_RDONLY) = 3<%s>`, rig.path("source/a.c"))
		rig.add(child, `fchdir(4<%s>) = 0`, rig.path("include"))
		rig.add(child, `newfstatat(AT_FDCWD, "x.h", {st_mode=S_IFREG|0644, st_size=12, ...}, 0) = 0`)
		rig.add(child, "+++ exited with 0 +++")
		rig.add(rig.pid, `openat(AT_FDCWD, "notes.txt", O_RDONLY) = 3<%s>`, rig.path("notes.txt"))
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	if got, want := rig.entries(test, build.NameKey), []string{
		"settings binary",
		"content go.mod",
		"exists include/x.h",
		"content notes.txt",
		"content source/a.c",
	}; !slices.Equal(got, want) {
		test.Fatalf("the read set is %q, want %q", got, want)
	}
}

// An inotify watch is a stat of the path it names, resolved against the thread's working directory as open's is, never
// against its first argument, the inotify instance (Node's ruling on #1vg4vek): adamic's fswatch watches a relative
// path, and joined onto anon_inode:inotify it was an absolute entry that isn't one, which refused chg_cy4m61a0's
// product test and its tree. A relative watch from a child that changed its directory, an absolute one, and one that
// failed each record as the stat they are, and nothing names the descriptor. Mutant: inotify_add_watch back in
// atCalls (red: the relative watch joined onto the descriptor, the product refused).
// Not parallel: newRig.
func TestAnInotifyWatchIsAStatOfItsPathFromTheWorkingDirectory(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	child := rig.pid + 1
	rig.window(build.Build, func() {
		rig.add(rig.pid, `clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD) = %d`, child)
		rig.add(child, `chdir(%q) = 0`, rig.path("include"))
		rig.add(child, `inotify_init1(IN_CLOEXEC) = 5<anon_inode:inotify>`)
		rig.add(child, `inotify_add_watch(5<anon_inode:inotify>, "x.h", IN_MODIFY|IN_CREATE) = 1`)
		rig.add(child, `inotify_add_watch(5<anon_inode:inotify>, %q, IN_CREATE) = 2`, rig.path("source/a.c"))
		rig.add(
			child,
			`inotify_add_watch(5<anon_inode:inotify>, "missing.h", IN_CREATE) = -1 ENOENT (No such file or directory)`,
		)
		rig.add(child, "+++ exited with 0 +++")
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	got := rig.entries(test, build.NameKey)
	for _, want := range []string{"exists include/x.h", "exists source/a.c"} {
		if !slices.Contains(got, want) {
			test.Errorf("the read set %q lacks %q", got, want)
		}
	}
	if !slices.ContainsFunc(got, func(entry string) bool { return strings.HasSuffix(entry, "include/missing.h") }) {
		test.Errorf("the read set %q lacks the failed watch of include/missing.h", got)
	}
	for _, entry := range got {
		if strings.Contains(entry, "anon_inode") || strings.Contains(entry, "inotify") {
			test.Errorf("the read set names the inotify descriptor: %q", entry)
		}
	}
}

// A build whose reads depend on what it read (a selector naming which file to read) is keyed by the selector: a
// change to it misses, the rebuild records its own reads first, and the earlier set still finds the earlier product
// when the tree goes back.
// Not parallel: newRig.
func TestAReadThatDependsOnAnotherRebuildsTracedAndKeepsBothSets(test *testing.T) {
	rig := newRig(test)
	write(test, rig.root, "selector.txt", "a\n")
	gitIn(test, rig.root, "add", "selector.txt")
	gitIn(test, rig.root, "commit", "-q", "-m", "selector")
	forgetTracked()
	reads := func(chosen string) {
		Product(test, port, building("built from "+chosen))
		build := rig.built(test)["port"]
		rig.window(build.Build, func() {
			rig.open(rig.pid, "selector.txt")
			rig.open(rig.pid, "source/"+chosen)
		})
		if settlement := rig.settle(test); len(settlement.Settled) != 1 {
			test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
		}
	}
	reads("a.c")
	first, readingError := reading(test, port)
	if readingError != nil {
		test.Fatal(readingError)
	}
	write(test, rig.root, "selector.txt", "b\n")
	if _, readingError := reading(
		test,
		port,
	); !errors.Is(readingError, ErrNotBuilt) || !strings.Contains(readingError.Error(), "content selector.txt") {
		test.Fatalf("a changed selector read as %v", readingError)
	}
	rig.retrace(test, "b")
	reads("b.c")
	second, readingError := reading(test, port)
	if readingError != nil || second == first {
		test.Fatalf("after the traced rebuild: %q, %v (the first was %q)", second, readingError, first)
	}
	if content, readError := os.ReadFile(
		filepath.Join(second, "product"),
	); readError != nil || string(content) != "built from b.c" {
		test.Fatalf("the rebuilt product reads %q, %v", content, readError)
	}
	write(test, rig.root, "selector.txt", "a\n")
	if found, readingError := reading(test, port); readingError != nil || found != first {
		test.Fatalf("back on the first tree: %q, %v; want %q", found, readingError, first)
	}
}

// What the build's own processes wrote before reading it is output, not input: it never joins the read set, in the
// home directory or in temp. A temp file another process wrote, outside the build's, is refused.
// Not parallel: newRig.
func TestWhatTheBuildMadeIsNeverRead(test *testing.T) {
	rig := newRig(test)
	home, homeDirectoryError := os.UserHomeDir()
	if homeDirectoryError != nil {
		test.Fatal(homeDirectoryError)
	}
	made := filepath.Join(home, ".adamic-made-by-the-build", "out.o")
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	tool, sibling := rig.pid+1, rig.pid+2
	rig.add(rig.pid, `mkdirat(AT_FDCWD, "/tmp/adamic-test-dir", 0700) = 0`)
	rig.add(rig.pid, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, sibling)
	rig.window(build.Build, func() {
		rig.add(rig.pid, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, tool)
		rig.write(tool, made)
		rig.open(tool, made)
		rig.open(tool, "/tmp/adamic-test-dir/input")
		rig.add(tool, "+++ exited with 0 +++")
		rig.open(rig.pid, made)
		rig.open(rig.pid, "source/a.c")
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	if got, want := rig.entries(
		test,
		build.NameKey,
	), []string{"settings binary", "content go.mod", "content source/a.c"}; !slices.Equal(got, want) {
		test.Fatalf("the read set is %q, want %q", got, want)
	}
	rig.retrace(test, "sibling")
	rig.lines = nil
	other := Inputs{Name: "sibling's"}
	Product(test, other, building("built"))
	build = rig.built(test)["sibling's"]
	// go test (the root) starts two test binaries; the one building reads what the other wrote.
	testBinary := rig.pid + 3
	rig.add(rig.pid, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, sibling)
	rig.write(sibling, "/tmp/adamic-test-sibling/out")
	rig.add(sibling, "+++ exited with 0 +++")
	rig.add(rig.pid, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, testBinary)
	rig.marker(testBinary, "build-begin", build.Build)
	rig.open(testBinary, "/tmp/adamic-test-sibling/out")
	rig.marker(testBinary, "build-end", build.Build)
	if settlement := rig.settle(
		test,
	); len(settlement.Refused) != 1 || !strings.Contains(settlement.Refused[0], "temp not made by this run") {
		test.Fatalf("a temp file a sibling made: settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
}

// A file the build read that git doesn't track is refused even when it is gone by the time the build settles (an
// installed node_modules, a generated file a test removed): it was there when it was read, so it is never absent.
// Not parallel: newRig.
func TestAnUntrackedReadIsRefusedEvenWhenItIsGone(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() {
		rig.open(rig.pid, "source/a.c")
		rig.open(rig.pid, "node_modules/left-pad/index.js")
		rig.missing(rig.pid, "node_modules/right-pad/index.js")
	})
	settlement := rig.settle(test)
	if len(settlement.Refused) != 1 ||
		!strings.Contains(settlement.Refused[0], "untracked: node_modules/left-pad/index.js") ||
		strings.Contains(settlement.Refused[0], "right-pad") {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
}

// Two settlements of one product on one tree never lose each other's reads: each set recorded while the other still
// values as recorded is their union, so a change to a file either build read misses, under any interleaving.
// Not parallel: newRig.
func TestSettlementsOfOneProductKeepEveryRead(test *testing.T) {
	rig := newRig(test)
	nameKey := NameKey(rig.root, port)
	names := []string{"source/a.c", "source/b.c", "include/x.h", "notes.txt", "go.sum", "go.mod"}
	done := make(chan error, len(names))
	for _, name := range names {
		go func() {
			_, _, _, recordUnionError := recordUnion(rig.root, rig.cache, nameKey, "port", readSet{
				Entries: []readEntry{{Kind: "content", Path: name}},
			}, func(key string) string {
				if createDirectoryError := os.MkdirAll(
					filepath.Join(rig.cache, key),
					0o755,
				); createDirectoryError != nil {
					test.Error(createDirectoryError)
				}
				return filepath.Join(rig.cache, key)
			})
			done <- recordUnionError
		}()
	}
	for range names {
		if recordUnionError := <-done; recordUnionError != nil {
			test.Fatal(recordUnionError)
		}
	}
	file, loadReadsError := loadReads(rig.cache, nameKey)
	if loadReadsError != nil {
		test.Fatal(loadReadsError)
	}
	if len(file.Sets) != 1 || len(file.Sets[0].Entries) != len(names) {
		test.Fatalf("after %d settlements on one tree: %+v", len(names), file.Sets)
	}
	for _, name := range names[:4] {
		before, readError := os.ReadFile(filepath.Join(rig.root, name))
		if readError != nil {
			test.Fatal(readError)
		}
		write(test, rig.root, name, "changed\n")
		if _, readingError := reading(
			test,
			port,
		); !errors.Is(readingError, ErrNotBuilt) || !strings.Contains(readingError.Error(), "content "+name) {
			test.Fatalf("a change to %s read as %v", name, readingError)
		}
		write(test, rig.root, name, string(before))
	}
}

// A checkout values a clean file by the id git's index holds, without reading it, and an unpacked source with no git
// hashes the same file to the same id; a file changed after git was asked is hashed, never valued by the stale id.
// Not parallel: newRig.
func TestAFileIsValuedByItsGitObject(test *testing.T) {
	rig := newRig(test)
	set := readSet{Entries: []readEntry{
		{Kind: "content", Path: "source/a.c"},
		{Kind: "content", Path: "go.mod"},
		{Kind: "listing", Path: "source"},
	}}
	nameKey := NameKey(rig.root, port)
	// Old enough to be clean by git's racy margin and ours.
	for _, name := range []string{"source/a.c", "go.mod"} {
		old := time.Now().Add(-time.Hour)
		if changeTimesError := os.Chtimes(filepath.Join(rig.root, name), old, old); changeTimesError != nil {
			test.Fatal(changeTimesError)
		}
	}
	gitIn(test, rig.root, "update-index", "--refresh", "-q")
	forgetTracked()
	inCheckout, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
	if evaluateError != nil {
		test.Fatal(evaluateError)
	}
	object, outputError := toolchain.GitCommand("-C", rig.root, "rev-parse", "HEAD:source/a.c").Output()
	if outputError != nil || inCheckout.values[0] != "file false "+strings.TrimSpace(string(object)) {
		test.Fatalf("source/a.c values %q, git names it %q (%v)", inCheckout.values[0], object, outputError)
	}
	unpacked := test.TempDir()
	for _, name := range []string{"source/a.c", "source/b.c", "go.mod"} {
		content, readError := os.ReadFile(filepath.Join(rig.root, name))
		if readError != nil {
			test.Fatal(readError)
		}
		write(test, unpacked, name, string(content))
	}
	if inSource, evaluateError := evaluate(
		unpacked,
		rig.cache,
		nameKey,
		set,
		0,
		nil,
	); evaluateError != nil || inSource.key != inCheckout.key {
		test.Fatalf("a checkout keyed %s, its unpacked source %s (%v)", inCheckout.key, inSource.key, evaluateError)
	}
	// Changed after git was asked, with git's answer still held: hashed, so the key moves. Valued by a new process: the
	// rig's trace makes this one hold what it valued for its life, and a traced run whose tree changed is refused
	// whole.
	write(test, rig.root, "source/a.c", "int a2;\n")
	forgetHeldForLife()
	if after, evaluateError := evaluate(
		rig.root,
		rig.cache,
		nameKey,
		set,
		0,
		nil,
	); evaluateError != nil || after.key == inCheckout.key {
		test.Fatalf("a file changed after git was asked kept its old id (%v)", evaluateError)
	}
}

// A product another test binary built (a sibling under go test, ended before this build) is an input, by its key:
// what a sibling wrote is never this build's output, and a product is a product whoever wrote it (review 1).
// Not parallel: newRig.
func TestASiblingsProductIsAnInput(test *testing.T) {
	rig := newRig(test)
	header := Inputs{Name: "header", Files: []string{"include"}}
	headerProduct := Product(test, header, building("header v1"))
	Product(test, port, building("port built from header v1"))
	built := rig.built(test)
	goTest, first, second := rig.pid, rig.pid+1, rig.pid+2
	rig.add(goTest, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, first)
	rig.marker(first, "build-begin", built["header"].Build)
	rig.open(first, "include/x.h")
	rig.write(first, filepath.Join(filepath.Dir(headerProduct), ".building-x", "product"))
	rig.add(first, `rename(%q, %q) = 0`, filepath.Join(filepath.Dir(headerProduct), ".building-x"), headerProduct)
	rig.marker(first, "build-end", built["header"].Build)
	rig.add(first, "+++ exited with 0 +++")
	rig.add(goTest, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, second)
	rig.marker(second, "build-begin", built["port"].Build)
	rig.open(second, filepath.Join(headerProduct, "product"))
	rig.open(second, "source/a.c")
	rig.marker(second, "build-end", built["port"].Build)
	rig.add(second, "+++ exited with 0 +++")
	if settlement := rig.settle(test); len(settlement.Settled) != 2 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	if got := rig.entries(test, built["port"].NameKey); !slices.Contains(got, "product "+built["header"].NameKey) {
		test.Fatalf("port's read set %q doesn't name header's product", got)
	}
	if _, readingError := reading(test, port); readingError != nil {
		test.Fatal(readingError)
	}
	write(test, rig.root, "include/x.h", "#define X 2\n")
	if _, readingError := reading(test, port); !errors.Is(readingError, ErrNotBuilt) {
		test.Fatalf("header's input changed and port read as %v", readingError)
	}
}

// Two products built at once in one test process each hold the other's reads in their windows (the superset Kirk
// accepted), but a read of a product while its build hadn't ended is that build writing its own output, never an
// input: both settle, and neither names the other (Home's dry run, Oct 11: bridge-test-api and tsgo-asan.a were each
// refused for reading the other, a cycle no key can value). A product read after its build ended stays an input,
// which TestAProductReadingAnotherIsKeyedByItsKey holds. Mutants: the rule dropped (the cycle refuses both); every
// product this trace built dropped (TestAProductReadingAnotherIsKeyedByItsKey reds).
// Not parallel: newRig.
func TestSiblingsBuildingAtOnceAreNotEachOthersInputs(test *testing.T) {
	rig := newRig(test)
	header := Inputs{Name: "header", Files: []string{"include"}}
	headerProduct := Product(test, header, building("header"))
	portProduct := Product(test, port, building("port"))
	built := rig.built(test)
	rig.marker(rig.pid, "build-begin", built["header"].Build)
	rig.marker(rig.pid, "build-begin", built["port"].Build)
	rig.open(rig.pid, "include/x.h")
	rig.write(rig.pid, filepath.Join(headerProduct, "product"))
	rig.open(rig.pid, filepath.Join(headerProduct, "product"))
	rig.open(rig.pid, "source/a.c")
	rig.write(rig.pid, filepath.Join(portProduct, "product"))
	rig.open(rig.pid, filepath.Join(portProduct, "product"))
	rig.marker(rig.pid, "build-end", built["header"].Build)
	rig.marker(rig.pid, "build-end", built["port"].Build)
	if settlement := rig.settle(test); len(settlement.Settled) != 2 || len(settlement.Refused) != 0 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	for _, pair := range [][2]string{{"header", "port"}, {"port", "header"}} {
		if got := rig.entries(test, built[pair[0]].NameKey); slices.Contains(got, "product "+built[pair[1]].NameKey) {
			test.Fatalf(
				"%s's read set names %s, a sibling still being built when it was read: %q",
				pair[0],
				pair[1],
				got,
			)
		}
	}
}

// A set that would read its own product back is refused, never recorded, since no runner can value it (#p80h8e6,
// #kfjqsnh: Eve's ab8e96b0's manifest found native-false and native-true, each built by its own test, and recorded each
// reading the other; every runner missed both). Here native-true's set reads native-false, whose newest set reads
// native-true: recordUnion refuses it and keeps native-true's file as it was. With an older set of native-false that
// doesn't read native-true and holds a product, native-false values by that set, but its newest still reads
// native-true, so once recorded the two files would read each other, one component, and no lookup would use the set
// (readComponents): it's refused the same way, and a runner finds native-true by its own test's set. A set reading its
// own product is refused too. Mutant: the record-time walk dropped (the variant with an older set is recorded).
// Not parallel: newRig.
func TestASetThatWouldReadItselfBackIsRefused(test *testing.T) {
	for _, olderUpstream := range []bool{false, true} {
		rig := newRig(test)
		nativeFalse, nativeTrue := fmt.Sprintf("%064x", 1), fmt.Sprintf("%064x", 2)
		record := func(nameKey string, entries ...readEntry) {
			test.Helper()
			set := readSet{Entries: sortedEntries(append([]readEntry{{Kind: "content", Path: "go.mod"}}, entries...))}
			evaluated, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
			if evaluateError != nil {
				test.Fatal(evaluateError)
			}
			set.Key = evaluated.key
			if recordReadsError := recordReads(rig.cache, nameKey, nameKey[62:], set); recordReadsError != nil {
				test.Fatal(recordReadsError)
			}
			if createDirectoryError := os.MkdirAll(
				filepath.Join(rig.cache, evaluated.key),
				0o755,
			); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
		}
		// native-true's own test's set, which reads nothing of native-false's.
		record(nativeTrue)
		if olderUpstream {
			record(nativeFalse)
		}
		// native-false as the manifest recorded it: reading native-true.
		record(nativeFalse, readEntry{Kind: "product", Path: nativeTrue})
		before, loadReadsError := loadReads(rig.cache, nativeTrue)
		if loadReadsError != nil {
			test.Fatal(loadReadsError)
		}
		for _, read := range []string{nativeFalse, nativeTrue} {
			set := readSet{
				Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: read}}),
			}
			_, evaluated, _, recordUnionError := recordUnion(rig.root, rig.cache, nativeTrue, "native-true", set, func(
				key string,
			) string {
				if createDirectoryError := os.MkdirAll(
					filepath.Join(rig.cache, key),
					0o755,
				); createDirectoryError != nil {
					test.Error(createDirectoryError)
				}
				return filepath.Join(rig.cache, key)
			})
			if recordUnionError == nil || !strings.Contains(recordUnionError.Error(), "cycle") {
				test.Fatalf(
					"older upstream %v: native-true reading %s, which reads it back: recorded %s, %v",
					olderUpstream,
					read[62:],
					evaluated.key,
					recordUnionError,
				)
			}
			after, loadReadsError := loadReads(rig.cache, nativeTrue)
			if loadReadsError != nil {
				test.Fatal(loadReadsError)
			}
			if len(after.Sets) != len(before.Sets) || after.Sets[0].Key != before.Sets[0].Key {
				test.Fatalf(
					"older upstream %v: a refused set changed native-true's file: %d sets, newest %s",
					olderUpstream,
					len(after.Sets),
					after.Sets[0].Key,
				)
			}
		}
		// A runner is a fresh process: nothing this one held answers for it.
		if found, productForError := productFor(
			rig.root,
			rig.cache,
			nativeTrue,
			0,
			productMemo{freshLookups: &productLookup{done: true}},
		); productForError != nil || found.key != before.Sets[0].Key {
			test.Fatalf(
				"older upstream %v: a runner looking up native-true found %+v, %v; its own test's set is %s",
				olderUpstream,
				found,
				productForError,
				before.Sets[0].Key,
			)
		}
	}
}

// Two products recorded at once, each set naming the other, as internal/lower's test.Parallel rows record theirs
// (Planner's M1): the reach-back check and the write hold one lock for the whole cache (lockReadsGraph), so the second
// checks after the first wrote, exactly one is refused, and the files hold no ring. reachBackChecked holds a recorder
// that passed its check until the other passes too, or a second goes by: under the lock the other can't, and without it
// both pass and both are recorded. Mutant: the lock dropped (both recorded).
// Not parallel: newRig, and reachBackChecked.
func TestTwoProductsRecordedAtOnceMakeNoRing(test *testing.T) {
	rig := newRig(test)
	first, second := fmt.Sprintf("%064x", 0x90), fmt.Sprintf("%064x", 0xa0)
	for _, nameKey := range []string{first, second} {
		set := readSet{Entries: []readEntry{{Kind: "content", Path: "go.mod"}}}
		evaluated, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
		if evaluateError != nil {
			test.Fatal(evaluateError)
		}
		set.Key = evaluated.key
		if recordReadsError := recordReads(rig.cache, nameKey, nameKey[60:], set); recordReadsError != nil {
			test.Fatal(recordReadsError)
		}
		write(test, filepath.Join(rig.cache, evaluated.key), "out", nameKey)
	}
	var arrivals atomic.Int32
	both := make(chan struct{})
	original := reachBackChecked
	test.Cleanup(func() { reachBackChecked = original })
	reachBackChecked = func(string) {
		if arrivals.Add(1) == 2 {
			close(both)
		}
		select {
		case <-both:
		case <-time.After(time.Second):
		}
	}
	forgetHeldForLife()
	refusals := make([]error, 2)
	var recorders sync.WaitGroup
	for index, pair := range [][2]string{{first, second}, {second, first}} {
		recorders.Go(func() {
			set := readSet{Entries: sortedEntries(
				[]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: pair[1]}},
			)}
			_, _, _, refusals[index] = recordUnion(rig.root, rig.cache, pair[0], pair[0][60:], set, func(
				key string,
			) string {
				if createDirectoryError := os.MkdirAll(
					filepath.Join(rig.cache, key),
					0o755,
				); createDirectoryError != nil {
					test.Error(createDirectoryError)
				}
				return filepath.Join(rig.cache, key)
			})
		})
	}
	recorders.Wait()
	refused := 0
	for _, refusal := range refusals {
		if refusal != nil {
			if !strings.Contains(refusal.Error(), "reads it back through recorded sets") {
				test.Fatalf("a recorder failed otherwise than refused: %v", refusal)
			}
			refused++
		}
	}
	components := map[string]string{}
	walkComponents(rig.cache, first, components)
	walkComponents(rig.cache, second, components)
	if refused != 1 || components[first] == components[second] {
		test.Fatalf(
			"two recorded at once, each naming the other: %d refused (%v), one component %v",
			refused,
			refusals,
			components[first] == components[second],
		)
	}
}

// A reach that runs through a file the walk can't read or decode could hide the edge that closes a ring, so it's
// refused as one, naming the file (Node's must on #egjbcre): reader's set reads upstream, whose set reads beyond, and
// beyond's file is garbled or unreadable. Through a beyond that isn't there, or is another version's, the walk sees no
// edge, so the set isn't refused as a cycle. Loom's copy-in walk names the same cases
// (TestACopyInWhoseWalkCantReadAFileIsRefused). Mutant: a read error back to no edges (both refusals recorded).
// Not parallel: newRig.
func TestAReachThroughAFileThatWontReadIsRefused(test *testing.T) {
	reader, upstream, beyond := fmt.Sprintf("%064x", 0xd0), fmt.Sprintf("%064x", 0xe0), fmt.Sprintf("%064x", 0xf0)
	for _, testCase := range []struct {
		name    string
		beyond  string
		mode    os.FileMode
		refused bool
	}{
		{"garbled", `{"version":` + strconv.Quote(readsVersion) + `,"sets":[{"key":5}]}`, 0o644, true},
		{"unreadable", `{"version":` + strconv.Quote(readsVersion) + `,"sets":[]}`, 0, true},
		{"not there", "", 0, false},
		{
			"another version's",
			`{"version":"reads v0","sets":[{"key":"k","entries":[{"kind":"product","path":"` + reader + `"}]}]}`,
			0o644,
			false,
		},
	} {
		rig := newRig(test)
		reaching, encodeError := json.Marshal(readsFile{
			Version: readsVersion,
			Name:    "upstream",
			Sets:    []readSet{{Key: fmt.Sprintf("%064x", 1), Entries: []readEntry{{Kind: "product", Path: beyond}}}},
		})
		if encodeError != nil {
			test.Fatal(encodeError)
		}
		write(test, rig.cache, upstream+".reads", string(reaching))
		if testCase.beyond != "" {
			write(test, rig.cache, beyond+".reads", testCase.beyond)
			if changeModeError := os.Chmod(
				filepath.Join(rig.cache, beyond+".reads"),
				testCase.mode,
			); changeModeError != nil {
				test.Fatal(changeModeError)
			}
		}
		if testCase.mode == 0 && testCase.beyond != "" && os.Getuid() == 0 {
			test.Logf("%s: skipped, root reads a 0000 file", testCase.name)
			continue
		}
		forgetHeldForLife()
		set := readSet{
			Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: upstream}}),
		}
		_, _, _, recordUnionError := recordUnion(rig.root, rig.cache, reader, "reader", set, func(key string) string {
			if createDirectoryError := os.MkdirAll(filepath.Join(rig.cache, key), 0o755); createDirectoryError != nil {
				test.Error(createDirectoryError)
			}
			return filepath.Join(rig.cache, key)
		})
		refused := recordUnionError != nil &&
			strings.Contains(recordUnionError.Error(), "can't be read") &&
			strings.Contains(recordUnionError.Error(), beyond[:12])
		if refused != testCase.refused ||
			!testCase.refused && recordUnionError != nil && strings.Contains(recordUnionError.Error(), "cycle") {
			test.Errorf("%s: %v, want refused as a reach back %v", testCase.name, recordUnionError, testCase.refused)
		}
		file, loadReadsError := loadReads(rig.cache, reader)
		if loadReadsError != nil {
			test.Errorf("%s: reader's read sets: %v", testCase.name, loadReadsError)
		}
		if testCase.refused && len(file.Sets) != 0 {
			test.Errorf("%s: a refused set was recorded: %+v", testCase.name, file.Sets)
		}
	}
}

// The under-way mark (freshMemo) refuses what the reach-back walk can't see: a product whose file changes between the
// walk and the valuation, reading nameKey back by then (one an output directory recorded arriving in the build cache,
// which location.ReadPlaces reads after it). The walk sees upstream's plain set; by the valuation upstream's only set
// reads reader and holds a product, so only meeting reader's own lookup under way refuses reader's set. Mutant: the
// memo unmarked (the set is recorded).
// Not parallel: newRig, and reachBackChecked.
func TestAnUpstreamChangedUnderTheValuationIsRefused(test *testing.T) {
	rig := newRig(test)
	reader, upstream := fmt.Sprintf("%064x", 0xb0), fmt.Sprintf("%064x", 0xc0)
	// keyed is set as it values now in a pass of its own, with its product in the cache.
	keyed := func(nameKey string, entries ...readEntry) readSet {
		test.Helper()
		forgetHeldForLife()
		set := readSet{Entries: sortedEntries(append([]readEntry{{Kind: "content", Path: "go.mod"}}, entries...))}
		evaluated, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
		if evaluateError != nil {
			test.Fatal(evaluateError)
		}
		set.Key = evaluated.key
		write(test, filepath.Join(rig.cache, evaluated.key), "out", nameKey+" "+evaluated.key)
		return set
	}
	for _, nameKey := range []string{reader, upstream} {
		if recordReadsError := recordReads(rig.cache, nameKey, nameKey[60:], keyed(nameKey)); recordReadsError != nil {
			test.Fatal(recordReadsError)
		}
	}
	readingBack := keyed(upstream, readEntry{Kind: "product", Path: reader})
	before, loadReadsError := loadReads(rig.cache, reader)
	if loadReadsError != nil {
		test.Fatal(loadReadsError)
	}
	original := reachBackChecked
	test.Cleanup(func() { reachBackChecked = original })
	reachBackChecked = func(nameKey string) {
		if nameKey != reader {
			return
		}
		if withReadsError := withReads(
			rig.cache,
			upstream,
			func(file *readsFile) error { file.Sets = []readSet{readingBack}; return nil },
		); withReadsError != nil {
			test.Error(withReadsError)
		}
	}
	forgetHeldForLife()
	set := readSet{
		Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: upstream}}),
	}
	_, evaluated, _, recordUnionError := recordUnion(rig.root, rig.cache, reader, "reader", set, func(
		key string,
	) string {
		if createDirectoryError := os.MkdirAll(filepath.Join(rig.cache, key), 0o755); createDirectoryError != nil {
			test.Error(createDirectoryError)
		}
		return filepath.Join(rig.cache, key)
	})
	if recordUnionError == nil || !strings.Contains(recordUnionError.Error(), "cycle") {
		test.Fatalf(
			"reader's set, whose upstream reads it back by its valuation: recorded %s, %v",
			evaluated.key,
			recordUnionError,
		)
	}
	after, loadReadsError := loadReads(rig.cache, reader)
	if loadReadsError != nil {
		test.Fatal(loadReadsError)
	}
	if len(after.Sets) != len(before.Sets) || after.Sets[0].Key != before.Sets[0].Key {
		test.Fatalf("a refused set changed reader's file: %d sets, newest %s", len(after.Sets), after.Sets[0].Key)
	}
}

// A product's answer is the same whatever its pass looked up first (#kfjqsnh), the one it gives looked up alone, since
// whether a recorded set may be used is a property of the recorded files alone (readComponents). 0ac52080's
// markdown-list-layout-lowered and its canary each recorded a set reading the other: lowered's newest reads the
// canary, the canary's newest reads lowered, and each has an older plain set, the canary's no longer matching the tree.
// The two are one component, so neither set reading the other is ever used: lowered is found by its plain set, the
// canary misses, and shared-v3, which reads both, misses with it. A miss falls back to its declared key and rebuilds,
// so the rule fails closed. In the variant, the canary's plain set matches, so the canary is found by it and shared-v3
// is found too. Every order of the three lookups in one pass gives each its answer looked up alone. Mutant: the rule
// turned off, so a set in its own product's component is used (the plain case: the canary is found alone by its set
// reading lowered).
// Not parallel: newRig.
func TestAProductsAnswerIsTheSameInAnyOrder(test *testing.T) {
	for _, olderCanaryMatches := range []bool{false, true} {
		rig := newRig(test)
		lowered, canary, shared := fmt.Sprintf("%064x", 0x10), fmt.Sprintf("%064x", 0x20), fmt.Sprintf("%064x", 0x30)
		// record keeps set under nameKey, keyed as it values now in a pass of its own, and its product, holding
		// content, when content isn't "" and the set values at all: shared-v3's doesn't when the canary misses, and
		// it's kept unkeyed.
		record := func(nameKey, content string, entries ...readEntry) string {
			test.Helper()
			forgetHeldForLife()
			set := readSet{Entries: sortedEntries(append([]readEntry{{Kind: "content", Path: "go.mod"}}, entries...))}
			evaluated, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
			set.Key = evaluated.key
			if recordReadsError := recordReads(rig.cache, nameKey, nameKey[60:], set); recordReadsError != nil {
				test.Fatal(recordReadsError)
			}
			if content != "" && evaluateError == nil {
				write(test, filepath.Join(rig.cache, evaluated.key), "out", content)
			}
			return evaluated.key
		}
		plainLowered := record(lowered, "lowered")
		// The canary's older set: with no product here it no longer matches, as 0ac52080's didn't.
		olderCanary := ""
		if olderCanaryMatches {
			olderCanary = "another canary"
		}
		plainCanary := record(canary, olderCanary, readEntry{Kind: "content", Path: "notes.txt"})
		record(canary, "canary", readEntry{Kind: "product", Path: lowered})
		record(lowered, "lowered reading the canary", readEntry{Kind: "product", Path: canary})
		sharedKey := record(
			shared,
			"shared",
			readEntry{Kind: "product", Path: lowered},
			readEntry{Kind: "product", Path: canary},
		)
		expected := map[string]string{lowered: plainLowered, canary: "", shared: ""}
		if olderCanaryMatches {
			expected[canary], expected[shared] = plainCanary, sharedKey
		}
		alone := map[string]string{}
		for _, nameKey := range []string{lowered, canary, shared} {
			forgetHeldForLife()
			looked, productForError := productFor(rig.root, rig.cache, nameKey, 0, nil)
			if productForError != nil || looked.key != expected[nameKey] {
				test.Fatalf(
					"older canary matching %v: %s alone gave %q (%s), %v; the rule gives %q",
					olderCanaryMatches,
					nameKey[60:],
					looked.key,
					looked.why,
					productForError,
					expected[nameKey],
				)
			}
			alone[nameKey] = looked.key
		}
		for _, order := range [][]string{
			{lowered, canary, shared}, {lowered, shared, canary}, {canary, lowered, shared},
			{canary, shared, lowered}, {shared, lowered, canary}, {shared, canary, lowered},
		} {
			forgetHeldForLife()
			known := productMemo{}
			for _, nameKey := range order {
				looked, productForError := productFor(rig.root, rig.cache, nameKey, 0, known)
				if productForError != nil || looked.key != alone[nameKey] {
					test.Errorf(
						"older canary matching %v, order %s: %s gave %q (%s), %v; alone it gives %q",
						olderCanaryMatches,
						orderNames(order),
						nameKey[60:],
						looked.key,
						looked.why,
						productForError,
						alone[nameKey],
					)
				}
			}
		}
	}
}

// A ring of three products, each with a set reading the next and a plain set, is one component however long the way
// back is: no set reading the next is ever used, so each is found by its plain set, and a fourth reading the ring is
// found through it, in every order of the four lookups in one pass as looked up alone. A set reading its own product
// is a component of one, and never used either. Mutant: only a pair reading each other cut (the ring's sets are used).
// Not parallel: newRig.
func TestARingOfProductsIsOneComponent(test *testing.T) {
	rig := newRig(test)
	ring := []string{fmt.Sprintf("%064x", 0x40), fmt.Sprintf("%064x", 0x50), fmt.Sprintf("%064x", 0x60)}
	reader, itself := fmt.Sprintf("%064x", 0x70), fmt.Sprintf("%064x", 0x80)
	// record keeps set under nameKey, keyed as it values now in a pass of its own, with its product holding content.
	record := func(nameKey, content string, entries ...readEntry) string {
		test.Helper()
		forgetHeldForLife()
		set := readSet{Entries: sortedEntries(append([]readEntry{{Kind: "content", Path: "go.mod"}}, entries...))}
		evaluated, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
		if evaluateError != nil {
			test.Fatal(evaluateError)
		}
		set.Key = evaluated.key
		if recordReadsError := recordReads(rig.cache, nameKey, nameKey[60:], set); recordReadsError != nil {
			test.Fatal(recordReadsError)
		}
		write(test, filepath.Join(rig.cache, evaluated.key), "out", content)
		return evaluated.key
	}
	expected := map[string]string{}
	for _, nameKey := range ring {
		expected[nameKey] = record(nameKey, "plain "+nameKey[60:])
	}
	for index, nameKey := range ring {
		record(nameKey, "reading the next "+nameKey[60:], readEntry{Kind: "product", Path: ring[(index+1)%len(ring)]})
	}
	expected[reader] = record(reader, "reader", readEntry{Kind: "product", Path: ring[0]})
	expected[itself] = record(itself, "plain itself")
	if recordReadsError := recordReads(rig.cache, itself, "itself", readSet{
		Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: itself}}),
	}); recordReadsError != nil {
		test.Fatal(recordReadsError)
	}
	all := append(slices.Clone(ring), reader)
	alone := map[string]string{}
	for _, nameKey := range append(slices.Clone(all), itself) {
		forgetHeldForLife()
		looked, productForError := productFor(rig.root, rig.cache, nameKey, 0, nil)
		if productForError != nil || looked.key != expected[nameKey] {
			test.Fatalf(
				"%s alone gave %q (%s), %v; the rule gives %q",
				nameKey[60:],
				looked.key,
				looked.why,
				productForError,
				expected[nameKey],
			)
		}
		alone[nameKey] = looked.key
	}
	var orders [][]string
	var permute func(order, rest []string)
	permute = func(order, rest []string) {
		if len(rest) == 0 {
			orders = append(orders, order)
			return
		}
		for index := range rest {
			permute(append(slices.Clone(order), rest[index]), append(slices.Clone(rest[:index]), rest[index+1:]...))
		}
	}
	permute(nil, all)
	if len(orders) != 24 {
		test.Fatalf("%d orders of four lookups", len(orders))
	}
	for _, order := range orders {
		forgetHeldForLife()
		known := productMemo{}
		for _, nameKey := range order {
			looked, productForError := productFor(rig.root, rig.cache, nameKey, 0, known)
			if productForError != nil || looked.key != alone[nameKey] {
				test.Errorf(
					"order %s: %s gave %q (%s), %v; alone it gives %q",
					orderNames(order),
					nameKey[60:],
					looked.key,
					looked.why,
					productForError,
					alone[nameKey],
				)
			}
		}
	}
}

// A ring shaped like lower agreement v2's 14 natives (#gjfdj0n, Hot's #zzrkp2c: about one line run in four red by Go's
// map order) is decided from the files alone: each native's newest set reads the next and its older set reads none, so
// every newest set reads into its own component and each native is found by its older set, whichever is asked first.
// One pass, sharing its memo as find.go's batch does, asks all 14 from each start in turn, and every native's key is
// the same from every start. Node's case on #gjfdj0n, a ring head B whose newest set reads A and whose older set reads
// none, beside an A whose only set reads B: B is found by its older set and A by none, asked first or second. Mutants,
// each red: the component rule dropped (a set reading back is looked up, so the memo answers by order); the rule cut to
// a set naming its own product.
// Not parallel: newRig.
func TestALowerAgreementRingIsDecidedFromEveryStart(test *testing.T) {
	rig := newRig(test)
	// record keeps set under nameKey, keyed as it values now in a pass of its own, with its product holding content.
	record := func(nameKey, content string, entries ...readEntry) string {
		test.Helper()
		forgetHeldForLife()
		set := readSet{Entries: sortedEntries(append([]readEntry{{Kind: "content", Path: "go.mod"}}, entries...))}
		evaluated, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
		if evaluateError != nil {
			test.Fatal(evaluateError)
		}
		set.Key = evaluated.key
		if recordReadsError := recordReads(rig.cache, nameKey, nameKey[60:], set); recordReadsError != nil {
			test.Fatal(recordReadsError)
		}
		write(test, filepath.Join(rig.cache, evaluated.key), "out", content)
		return evaluated.key
	}
	ring := []string{}
	for index := range 14 {
		ring = append(ring, fmt.Sprintf("%064x", 0x100+index))
	}
	plain := map[string]string{}
	for _, nameKey := range ring {
		plain[nameKey] = record(nameKey, "older "+nameKey[60:])
	}
	for index, nameKey := range ring {
		record(nameKey, "newest "+nameKey[60:], readEntry{Kind: "product", Path: ring[(index+1)%len(ring)]})
	}
	for start := range ring {
		forgetHeldForLife()
		known := productMemo{}
		for step := range ring {
			nameKey := ring[(start+step)%len(ring)]
			looked, productForError := productFor(rig.root, rig.cache, nameKey, 0, known)
			if productForError != nil || looked.key != plain[nameKey] {
				test.Errorf(
					"from %s, %s gave %q (%s), %v; its older set's key is %q",
					ring[start][60:],
					nameKey[60:],
					looked.key,
					looked.why,
					productForError,
					plain[nameKey],
				)
			}
		}
	}

	head, follower := fmt.Sprintf("%064x", 0x200), fmt.Sprintf("%064x", 0x201)
	headPlain := record(head, "head's older")
	// The follower first, so the head's newest set values while its follower is found, as a ring forms in a tree.
	record(follower, "follower", readEntry{Kind: "product", Path: head})
	record(head, "head's newest", readEntry{Kind: "product", Path: follower})
	for _, order := range [][]string{{head, follower}, {follower, head}} {
		forgetHeldForLife()
		known := productMemo{}
		for _, nameKey := range order {
			looked, productForError := productFor(rig.root, rig.cache, nameKey, 0, known)
			want := map[string]string{head: headPlain, follower: ""}[nameKey]
			if productForError != nil || looked.key != want || nameKey == follower && looked.directory != "" {
				test.Errorf(
					"order %s: %s gave %q (%s), %v; want %q",
					orderNames(order),
					nameKey[60:],
					looked.key,
					looked.why,
					productForError,
					want,
				)
			}
		}
	}
}

// orderNames is an order of name keys by their last four digits, for a failure's message.
func orderNames(order []string) string {
	names := []string{}
	for _, nameKey := range order {
		names = append(names, nameKey[60:])
	}
	return strings.Join(names, ", ")
}

// A product many others read is valued once per pass: 12 layers of 3 products, each reading the 3 below, is 3^12
// evaluations without a memo (Home's dry run, Oct 11: nine traces settled for over two hours, ten deep) and 36 with
// one. Two products reading each other fail at once, named as a cycle. The lookups are counted, never timed, so the
// check holds on a box of any speed. Mutants: productFor without its memo (the graph's lookups run past 36); the cycle
// never marked (it runs to depth 16 down every branch).
// Not parallel: newRig.
func TestAProductIsValuedOncePerPass(test *testing.T) {
	rig := newRig(test)
	nameKeyOf := func(layer, index int) string {
		return fmt.Sprintf("%064x", layer*16+index+1)
	}
	for layer := range 12 {
		for index := range 3 {
			set := readSet{Entries: []readEntry{{Kind: "content", Path: "go.mod"}}}
			if layer > 0 {
				for below := range 3 {
					set.Entries = append(set.Entries, readEntry{Kind: "product", Path: nameKeyOf(layer-1, below)})
				}
			}
			set.Entries = sortedEntries(set.Entries)
			evaluated, evaluateError := evaluate(rig.root, rig.cache, nameKeyOf(layer, index), set, 0, nil)
			if evaluateError != nil {
				test.Fatal(evaluateError)
			}
			set.Key = evaluated.key
			if recordReadsError := recordReads(
				rig.cache,
				nameKeyOf(layer, index),
				fmt.Sprintf("layer %d product %d", layer, index),
				set,
			); recordReadsError != nil {
				test.Fatal(recordReadsError)
			}
			if createDirectoryError := os.MkdirAll(
				filepath.Join(rig.cache, evaluated.key),
				0o755,
			); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
		}
	}
	lookedUp := productsLookedUp.Load()
	top, productForError := productFor(rig.root, rig.cache, nameKeyOf(11, 0), 0, nil)
	if productForError != nil || top.directory == "" {
		test.Fatalf("the top of the graph: %+v, %v", top, productForError)
	}
	if lookups := productsLookedUp.Load() - lookedUp; lookups > 36 {
		test.Fatalf("valuing 36 products looked them up %d times", lookups)
	}
	cycle := func(from, to string) {
		test.Helper()
		set := readSet{
			Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: to}}),
		}
		if recordReadsError := recordReads(rig.cache, from, "cycle "+from[:4], set); recordReadsError != nil {
			test.Fatal(recordReadsError)
		}
	}
	first, second := strings.Repeat("e", 64), strings.Repeat("f", 64)
	cycle(first, second)
	cycle(second, first)
	looked, productForError := productFor(rig.root, rig.cache, first, 0, nil)
	if productForError != nil || looked.directory != "" || !strings.Contains(looked.why, "cycle") {
		test.Fatalf("two products reading each other: %+v, %v", looked, productForError)
	}
}

// A write into the tree by any process of the run (go generate before go test, a test rewriting a golden file)
// refuses every build: what they read isn't the tree that would be keyed (review 1).
// Not parallel: newRig.
func TestATreeWriteAnywhereInTheRunRefusesIt(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built from generated"))
	build := rig.built(test)["port"]
	shell, generate, testBinary := rig.pid, rig.pid+1, rig.pid+2
	rig.add(shell, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, generate)
	rig.open(generate, "include/x.h")
	rig.write(generate, "source/a.c")
	rig.add(generate, "+++ exited with 0 +++")
	rig.add(shell, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, testBinary)
	rig.marker(testBinary, "build-begin", build.Build)
	rig.open(testBinary, "source/a.c")
	rig.marker(testBinary, "build-end", build.Build)
	if settlement := rig.settle(
		test,
	); len(settlement.Refused) != 1 || !strings.Contains(settlement.Refused[0], "tree write: source/a.c") {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
}

// A read set is valued when the run settles, so a tree that changed during the run (a commit, an edit) refuses every
// build rather than key what was built under what the tree is now (review 2).
// Not parallel: newRig.
func TestATreeThatChangedDuringTheRunRefusesIt(test *testing.T) {
	for name, run := range map[string]struct{ before, during func(rig *rig) }{
		"a commit": {during: func(rig *rig) {
			write(test, rig.root, "source/a.c", "int a_changed_mid_run;\n")
			gitIn(test, rig.root, "commit", "-qam", "next")
		}},
		"an edit":           {during: func(rig *rig) { write(test, rig.root, "notes.txt", "edited mid-run\n") }},
		"an untracked file": {during: func(rig *rig) { write(test, rig.root, "left.txt", "a leftover\n") }},
		// Status says a file is modified, never what it holds: one dirty before the run and edited again during it.
		"a dirty file edited again": {
			before: func(rig *rig) { write(test, rig.root, "source/a.c", "int dirty_before;\n") },
			during: func(rig *rig) { write(test, rig.root, "source/a.c", "int edited_mid_run;\n") },
		},
		"an untracked file edited again": {
			before: func(rig *rig) { write(test, rig.root, "left.txt", "a leftover\n") },
			during: func(rig *rig) { write(test, rig.root, "left.txt", "another leftover\n") },
		},
		"a submodule's dirty file edited again": {
			before: func(rig *rig) {
				module := test.TempDir()
				write(test, module, "inner.c", "int inner;\n")
				gitIn(test, module, "init", "-q")
				gitIn(test, module, "add", ".")
				gitIn(test, module, "commit", "-q", "-m", "module")
				gitIn(test, rig.root, "-c", "protocol.file.allow=always", "submodule", "add", "-q", module, "module")
				gitIn(test, rig.root, "commit", "-q", "-m", "module")
				write(test, rig.root, "module/inner.c", "int dirty_before;\n")
			},
			during: func(rig *rig) { write(test, rig.root, "module/inner.c", "int edited_mid_run;\n") },
		},
		"a package upgraded": {
			before: func(rig *rig) {
				dpkg := test.TempDir()
				write(test, dpkg, "status", "Package: libc6-dev\nArchitecture: amd64\nVersion: 2.39-0ubuntu8\n")
				original := dpkgDirectory
				dpkgDirectory = dpkg
				test.Cleanup(func() { dpkgDirectory = original })
			},
			during: func(rig *rig) {
				write(
					test,
					dpkgDirectory,
					"status",
					"Package: libc6-dev\nArchitecture: amd64\nVersion: 2.39-0ubuntu9\n",
				)
			},
		},
	} {
		// Not parallel: newRig changes the working directory (test.Chdir), repositoryRoot and the
		// build environment (ADAMIC_BUILD_TRACE, ADAMIC_BUILD_CACHE_DIR) through test.Setenv.
		test.Run(name, func(test *testing.T) {
			rig := newRig(test)
			if run.before != nil {
				run.before(rig)
				forgetTracked()
			}
			before, treeStateError := TreeState()
			if treeStateError != nil {
				test.Fatal(treeStateError)
			}
			rig.before = before
			Product(test, port, building("built"))
			rig.window(rig.built(test)["port"].Build, func() { rig.open(rig.pid, "source/a.c") })
			run.during(rig)
			forgetTracked()
			if settlement := rig.settle(test); len(settlement.Refused) != 1 ||
				!strings.Contains(settlement.Refused[0], "the tree changed during the run") {
				test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
			}
		})
	}
}

// What a build reads of the machine is keyed (review 3): a file a package installed by the package's version, a link,
// a directory and a file no package owns by themselves; an upgrade or a changed file misses.
// Not parallel: newRig, and it points the machine's places and dpkg's database at the test.
func TestWhatABuildReadsOfTheMachineIsKeyed(test *testing.T) {
	unhanded(test)
	rig := newRig(test)
	machine, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	system := filepath.Join(machine, "usr")
	dpkg := filepath.Join(machine, "dpkg")
	ld, stdio, crt := filepath.Join(
		system,
		"bin/ld",
	), filepath.Join(system, "include/stdio.h"), filepath.Join(system, "lib/gcc/crtbegin.o")
	installed := map[string]string{ld: "the linker", stdio: "int printf(const char *, ...);"}
	for path, content := range installed {
		write(test, filepath.Dir(path), filepath.Base(path), content)
	}
	write(test, system, "lib/gcc/crtbegin.o", "an object no package owns")
	if symlinkError := os.Symlink(ld, filepath.Join(system, "cc")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	sums := func(path string) string {
		return fmt.Sprintf("%x  %s\n", md5.Sum([]byte(installed[path])), strings.TrimPrefix(path, "/"))
	}
	write(test, dpkg, "info/binutils:amd64.list", system+"/bin\n"+ld+"\n")
	write(test, dpkg, "info/binutils:amd64.md5sums", sums(ld))
	write(test, dpkg, "info/libc6-dev:amd64.list", stdio+"\n")
	write(test, dpkg, "info/libc6-dev:amd64.md5sums", sums(stdio))
	status := func(libc string) {
		write(
			test,
			dpkg,
			"status",
			"Package: binutils\nArchitecture: amd64\nVersion: 2.42-4\n\n"+
				"Package: libc6-dev\nArchitecture: amd64\nVersion: "+
				libc+
				"\n",
		)
		packageIndexes.Delete(dpkg)
	}
	status("2.39-0ubuntu8")
	originalPlaces, originalDpkg := systemPlaces, dpkgDirectory
	systemPlaces, dpkgDirectory = []string{system}, dpkg
	test.Cleanup(func() { systemPlaces, dpkgDirectory = originalPlaces, originalDpkg; packageIndexes.Delete(dpkg) })
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	child := rig.pid + 1
	rig.window(build.Build, func() {
		rig.open(rig.pid, "source/a.c")
		rig.add(rig.pid, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, child)
		rig.add(child, `execve(%q, ["ld"], 0x7ffd /* 30 vars */) = 0`, ld)
		rig.open(child, crt)
		rig.list(child, filepath.Join(system, "lib/gcc"))
		rig.open(child, stdio)
		rig.add(
			child,
			`newfstatat(AT_FDCWD, %q, {st_mode=S_IFLNK|0777, st_size=7, ...}, AT_SYMLINK_NOFOLLOW) = 0`,
			filepath.Join(system, "cc"),
		)
		rig.add(child, "+++ exited with 0 +++")
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	got := rig.entries(test, build.NameKey)
	for _, want := range []string{
		"system " + ld,
		"system " + stdio,
		"system " + crt,
		"system " + filepath.Join(system, "lib/gcc"),
		"system " + filepath.Join(system, "cc"),
	} {
		if !slices.Contains(got, want) {
			test.Fatalf("the read set %q lacks %q", got, want)
		}
	}
	if value := systemValue(stdio); value != "package libc6-dev:amd64 version 2.39-0ubuntu8" {
		test.Fatalf("a file dpkg installed values %q", value)
	}
	if _, readingError := reading(test, port); readingError != nil {
		test.Fatal(readingError)
	}
	status("2.39-0ubuntu9")
	if _, readingError := reading(
		test,
		port,
	); !errors.Is(readingError, ErrNotBuilt) || !strings.Contains(readingError.Error(), "system "+stdio) {
		test.Fatalf("libc6-dev upgraded and port read as %v", readingError)
	}
	status("2.39-0ubuntu8")
	// Edited in place, the package's version unchanged: dpkg's md5 no longer matches, so it is keyed by its content.
	write(test, system, "include/stdio.h", "int printf(const char *, ...); /* patched */")
	if _, readingError := reading(
		test,
		port,
	); !errors.Is(readingError, ErrNotBuilt) || !strings.Contains(readingError.Error(), "system "+stdio) {
		test.Fatalf("an installed file edited in place, port read as %v", readingError)
	}
	write(test, system, "include/stdio.h", installed[stdio])
	if _, readingError := reading(test, port); readingError != nil {
		test.Fatalf("the file restored: %v", readingError)
	}
	write(test, system, "lib/gcc/crtbegin.o", "another object")
	if _, readingError := reading(
		test,
		port,
	); !errors.Is(readingError, ErrNotBuilt) || !strings.Contains(readingError.Error(), "system "+crt) {
		test.Fatalf("an unowned file changed and port read as %v", readingError)
	}
}

// A file git stops comparing with its index (assume-unchanged, skip-worktree) is hashed, never valued by its index
// id, which may be stale (review 4).
// Not parallel: newRig.
func TestAFileGitStopsComparingIsHashed(test *testing.T) {
	for _, flag := range []string{"--assume-unchanged", "--skip-worktree"} {
		// Not parallel: newRig changes the working directory (test.Chdir), repositoryRoot and the
		// build environment (ADAMIC_BUILD_TRACE, ADAMIC_BUILD_CACHE_DIR) through test.Setenv.
		test.Run(flag, func(test *testing.T) {
			rig := newRig(test)
			set := readSet{Entries: []readEntry{{Kind: "content", Path: "source/a.c"}}}
			nameKey := NameKey(rig.root, port)
			old := time.Now().Add(-time.Hour)
			if changeTimesError := os.Chtimes(
				filepath.Join(rig.root, "source/a.c"),
				old,
				old,
			); changeTimesError != nil {
				test.Fatal(changeTimesError)
			}
			gitIn(test, rig.root, "update-index", "--refresh", "-q")
			forgetTracked()
			before, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
			if evaluateError != nil {
				test.Fatal(evaluateError)
			}
			gitIn(test, rig.root, "update-index", flag, "source/a.c")
			write(test, rig.root, "source/a.c", "int Z;\n")
			if changeTimesError := os.Chtimes(
				filepath.Join(rig.root, "source/a.c"),
				old,
				old,
			); changeTimesError != nil {
				test.Fatal(changeTimesError)
			}
			forgetTracked()
			// Valued by a new process, as after the edit above: the rig's trace makes this one hold what it valued.
			forgetHeldForLife()
			after, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
			if evaluateError != nil {
				test.Fatal(evaluateError)
			}
			if after.key == before.key {
				test.Fatalf("source/a.c edited under %s kept its key", flag)
			}
		})
	}
}

// The binary's build settings (tags, ldflags, -race, `GOEXPERIMENT`) are in the recipe: a binary built otherwise finds
// none of the products this one built (review 5).
// Not parallel: newRig, and it sets the settings the key is valued with.
func TestTheBinarysBuildSettingsKeyItsProducts(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	rig.window(rig.built(test)["port"].Build, func() { rig.open(rig.pid, "source/a.c") })
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	if _, readingError := reading(test, port); readingError != nil {
		test.Fatal(readingError)
	}
	settingsOverride = binarySettings() + "\n-race=true"
	test.Cleanup(func() { settingsOverride = "" })
	if _, readingError := reading(
		test,
		port,
	); !errors.Is(readingError, ErrNotBuilt) || !strings.Contains(readingError.Error(), "settings binary") {
		test.Fatalf("a binary built with -race read as %v", readingError)
	}
}

// A read set file of another version (v2 had a package kind, gone since) is no read set: never valued, never trusted.
// Not parallel: newRig.
func TestAReadSetFileOfAnotherVersionIsIgnored(test *testing.T) {
	rig := newRig(test)
	nameKey := NameKey(rig.root, port)
	write(test, rig.cache, nameKey+".reads", `{"version": "buildcache reads v2", "name": "port", "sets": [{"key": "`+
		strings.Repeat("a", 64)+
		`", "entries": [{"kind": "package", "path": "libc6-dev:amd64"}]}]}`)
	if file, loadReadsError := loadReads(rig.cache, nameKey); loadReadsError != nil || len(file.Sets) != 0 {
		test.Fatalf("a v2 read set file loaded as %+v, %v", file, loadReadsError)
	}
}

// A machine file's hash is kept across processes in the build cache, by path, inode, modification time and size: a
// later process reads it back without hashing, and a file changed in place is hashed again.
// Not parallel: newRig.
func TestAMachineFilesHashIsKeptAcrossProcesses(test *testing.T) {
	rig := newRig(test)
	path := filepath.Join(test.TempDir(), "crtbegin.o")
	write(test, filepath.Dir(path), "crtbegin.o", "an object")
	first := systemValue(path)
	entries, readDirectoryError := os.ReadDir(filepath.Join(rig.cache, "machine"))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	if len(entries) != 1 {
		test.Fatalf("the machine cache holds %d entries", len(entries))
	}
	// Another process: nothing in memory; what the cache holds is what it reads.
	kept := filepath.Join(rig.cache, "machine", entries[0].Name())
	if writeError := os.WriteFile(kept, []byte("kept-by-an-earlier-process"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	systemContents.Range(func(key, _ any) bool { systemContents.Delete(key); return true })
	if got := systemValue(path); got != "file false kept-by-an-earlier-process" {
		test.Fatalf("another process valued it %q, after %q", got, first)
	}
	write(test, filepath.Dir(path), "crtbegin.o", "another object, longer")
	if got := systemValue(path); got == first || strings.Contains(got, "kept-by") {
		test.Fatalf("a file changed in place valued %q", got)
	}
}

// The report Loom's tree builder reads (ADAMIC_TRACE_REPORT, one JSON line each): a settled product by its name, name
// key, key and how many reads its set names; a refused one by its reason and no key; and a run that can't be keyed by
// a lost line first, then each of its products refused. Mutants: a settled report without its key, a refusal never
// reported, the lost line dropped, and a field renamed off the wire (nameKey).
// Not parallel: newRig.
func TestTheReportNamesEachProductsOutcome(test *testing.T) {
	// lines reads the report back, each line's fields by name with their values as the wire spells them: a string
	// quoted, a number bare.
	lines := func(test *testing.T, reports []Report) []map[string]string {
		test.Helper()
		file := filepath.Join(test.TempDir(), "report.jsonl")
		if writeReportError := WriteReport(file, reports); writeReportError != nil {
			test.Fatal(writeReportError)
		}
		content, readError := os.ReadFile(file)
		if readError != nil {
			test.Fatal(readError)
		}
		var found []map[string]string
		for _, line := range strings.Split(strings.TrimSuffix(string(content), "\n"), "\n") {
			var fields map[string]json.RawMessage
			if decodeError := json.Unmarshal([]byte(line), &fields); decodeError != nil {
				test.Fatalf("a report line isn't JSON: %q: %v", line, decodeError)
			}
			spelled := map[string]string{}
			for name, value := range fields {
				spelled[name] = string(value)
			}
			found = append(found, spelled)
		}
		return found
	}
	// quoted is a string field's value as the wire spells it.
	quoted := func(test *testing.T, value string) string {
		test.Helper()
		encoded, encodeError := json.Marshal(value)
		if encodeError != nil {
			test.Fatal(encodeError)
		}
		return string(encoded)
	}
	rig := newRig(test)
	header := Inputs{Name: "header", Files: []string{"include"}}
	Product(test, header, building("header"))
	Product(test, port, building("port"))
	built := rig.built(test)
	rig.window(built["header"].Build, func() { rig.open(rig.pid, "include/x.h") })
	write(test, rig.root, "scratch.txt", "x")
	rig.window(built["port"].Build, func() {
		rig.open(rig.pid, "source/a.c")
		rig.open(rig.pid, "scratch.txt")
	})
	settlement := rig.settle(test)
	got := lines(test, settlement.Reports)
	if len(got) != 2 {
		test.Fatalf("the report is %v; want header settled and port refused", got)
	}
	file, loadReadsError := loadReads(rig.cache, built["header"].NameKey)
	if loadReadsError != nil || len(file.Sets) != 1 {
		test.Fatalf("header's read sets: %+v, %v", file, loadReadsError)
	}
	settled := map[string]string{
		"name":    `"header"`,
		"nameKey": quoted(test, built["header"].NameKey),
		"key":     quoted(test, file.Sets[0].Key),
		"outcome": `"settled"`,
		"reads":   strconv.Itoa(len(file.Sets[0].Entries)),
		"window":  quoted(test, BuildSuperset),
	}
	if fmt.Sprint(got[0]) != fmt.Sprint(settled) {
		test.Fatalf("the settled line is %v; want %v", got[0], settled)
	}
	if got[1]["name"] != `"port"` ||
		got[1]["nameKey"] != quoted(test, built["port"].NameKey) ||
		got[1]["outcome"] != `"refused"` ||
		!strings.Contains(got[1]["reason"], "untracked: scratch.txt") ||
		got[1]["key"] != "" {
		test.Fatalf("the refused line is %v", got[1])
	}
	rig = newRig(test)
	Product(test, port, building("built in a tree it wrote"))
	build := rig.built(test)["port"]
	rig.write(rig.pid, "include/x.h")
	rig.window(build.Build, func() { rig.open(rig.pid, "source/a.c") })
	got = lines(test, rig.settle(test).Reports)
	if len(got) != 2 {
		test.Fatalf("the report of a run that can't be keyed is %v; want the lost line, then port refused", got)
	}
	if len(got[0]) != 2 ||
		got[0]["outcome"] != `"lost"` ||
		!strings.Contains(got[0]["reason"], "tree write: include/x.h") {
		test.Fatalf("the lost line is %v", got[0])
	}
	if got[1]["name"] != `"port"` || got[1]["outcome"] != `"refused"` || got[1]["key"] != "" {
		test.Fatalf("a product of a lost run reads %v", got[1])
	}
}

// strace writes a path's bytes outside printable ASCII as octal escapes, in a quoted argument and in a path it decodes
// from a descriptor alike (strace 6.8 on Home: openat(AT_FDCWD, "w\303\251.txt", O_RDONLY) = 3</tmp/w\303\251.txt>),
// and git ls-files -z names the same file by its bytes. Every spelling is read back to its bytes, so a tracked file
// with such a name is keyed, never refused as untracked (Home's dry run, Oct 11: internal/oracle/testdata/walking/é.txt
// and reading/\357\277\275.txt refused 29 products). Mutants: the opened path, the listed directory, or an at-call's
// directory left escaped, or the directory fchdir moves to.
// Not parallel: newRig.
func TestAPathStraceEscapesIsReadAsItsBytes(test *testing.T) {
	rig := newRig(test)
	write(test, rig.root, "source/é.c", "int e;\n")
	write(test, rig.root, "dé/x.txt", "x\n")
	write(test, rig.root, "dé/\uFFFD.txt", "replacement\n")
	gitIn(test, rig.root, "add", ".")
	gitIn(test, rig.root, "commit", "-q", "-m", "names outside ASCII")
	forgetTracked()
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	escaped := func(name string) string {
		var spelled strings.Builder
		for _, character := range []byte(rig.path(name)) {
			if character < 0x20 ||
				character >= 0x7f ||
				character == '"' ||
				character == '<' ||
				character == '>' ||
				character == '\\' {
				fmt.Fprintf(&spelled, `\%o`, character)
				continue
			}
			spelled.WriteByte(character)
		}
		return spelled.String()
	}
	rig.window(build.Build, func() {
		rig.add(
			rig.pid,
			`openat(AT_FDCWD, "%s", O_RDONLY|O_CLOEXEC) = 3<%s>`,
			escaped("source/é.c"),
			escaped("source/é.c"),
		)
		rig.add(rig.pid, `openat(AT_FDCWD, "%s", O_RDONLY|O_DIRECTORY|O_CLOEXEC) = 4<%s>`, escaped("dé"), escaped("dé"))
		rig.add(rig.pid, `getdents64(4<%s>, 0x55d0 /* 4 entries */, 32768) = 112`, escaped("dé"))
		rig.add(rig.pid, `openat(4<%s>, "x.txt", O_RDONLY|O_CLOEXEC) = 5<%s>`, escaped("dé"), escaped("dé/x.txt"))
		rig.add(
			rig.pid,
			`openat(4<%s>, "\357\277\275.txt", O_RDONLY|O_CLOEXEC) = 6<%s>`,
			escaped("dé"),
			escaped("dé/\uFFFD.txt"),
		)
		rig.add(rig.pid, `fchdir(4<%s>) = 0`, escaped("dé"))
		rig.add(rig.pid, `newfstatat(AT_FDCWD, "y.txt", 0x7ffd5e1c, 0) = -1 ENOENT (No such file or directory)`)
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 1 || len(settlement.Refused) != 0 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	got := rig.entries(test, build.NameKey)
	for _, want := range []string{
		"content source/é.c",
		"listing dé",
		"content dé/x.txt",
		"content dé/\uFFFD.txt",
		"exists dé/y.txt",
	} {
		if !slices.Contains(got, want) {
			test.Fatalf("the read set %q doesn't name %q", got, want)
		}
	}
}

// A machine file reached through a link is keyed as itself, never as what its descriptor decodes to: WSL makes
// /etc/resolv.conf a link to /mnt/wsl/resolv.conf, and strace decodes the open's descriptor to the target, a place no
// key can name (Workshop, Oct 12: every traced store lookup's DNS read refused its product, 866 of 866 in the smoke's
// tree). Mutant: the decoded target recorded for a machine file too, refused as other.
// Not parallel: newRig.
func TestAMachineFileThroughALinkIsKeyedAsItself(test *testing.T) {
	if _, statError := os.Stat("/etc/resolv.conf"); statError != nil {
		test.Skip("no /etc/resolv.conf here")
	}
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() {
		rig.add(rig.pid, `openat(AT_FDCWD, "/etc/resolv.conf", O_RDONLY|O_CLOEXEC) = 3</mnt/wsl/resolv.conf>`)
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 1 || len(settlement.Refused) != 0 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	if got := rig.entries(test, build.NameKey); !slices.Contains(got, "system /etc/resolv.conf") ||
		slices.ContainsFunc(got, func(entry string) bool { return strings.Contains(entry, "/mnt/wsl") }) {
		test.Fatalf("the read set %q doesn't key /etc/resolv.conf as itself alone", got)
	}
}

// A build that opens one of the Windows GPU driver's libraries (WSL's mount) refuses its product: the driver is its
// box's Windows version, which no key names (#6eexfyv). Only a look at it is keyed, as a system path. Mutant: the
// library opened keyed as a system file.
// Not parallel: newRig.
func TestABuildThatOpensWslsDriverRefuses(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() {
		rig.add(rig.pid, `openat(AT_FDCWD, "/usr/lib/wsl/lib/libcuda.so.1", O_RDONLY|O_CLOEXEC) = 3`)
	})
	if settlement := rig.settle(test); len(settlement.Refused) != 1 ||
		!strings.Contains(settlement.Refused[0], "the Windows GPU driver: /usr/lib/wsl/lib/libcuda.so.1") {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
}

// A build that reads the machine's time zone refuses its product: /etc/localtime is whatever zone the box was set to,
// which no key names (#cbw5jtf, Server against the house, Oct 12). A look at it is keyed as a system path. Mutant: the
// zone file read keyed as a system file.
// Not parallel: newRig.
func TestABuildThatReadsTheMachinesTimeZoneRefuses(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() {
		rig.add(rig.pid, `openat(AT_FDCWD, "/etc/localtime", O_RDONLY|O_CLOEXEC) = 3`)
	})
	if settlement := rig.settle(test); len(settlement.Refused) != 1 ||
		!strings.Contains(settlement.Refused[0], "the machine's time zone: /etc/localtime") {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
}

// What the loader looked for and missed in its own directories (a soname its cache doesn't name, tried in each) is
// keyed path by path, so a library later installed there moves the key, which lets the loader's cache leave those
// directories out (#6eexfyv). A machine directory a build only stat'd or opened to search is keyed by whether and as
// what it exists, never by its names, which are whatever the machine installed; one it listed (getdents) is keyed by
// its names (#vdha67a). Mutants: the loader's misses dropped; a stat'd directory keyed by its names; a listed one keyed
// by existence.
// Not parallel: newRig.
func TestTheLoadersMissesAndALookedIntoMachineDirectoryAreKeyedHonestly(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() {
		rig.add(
			rig.pid,
			`openat(AT_FDCWD, "/lib/x86_64-linux-gnu/libadamic-absent.so.1", O_RDONLY|O_CLOEXEC) = -1 ENOENT (No such file or directory)`,
		)
		rig.add(rig.pid, `newfstatat(AT_FDCWD, "/usr/bin", {st_mode=S_IFDIR|0755, st_size=4096, ...}, 0) = 0`)
		rig.add(rig.pid, `openat(AT_FDCWD, "/usr/lib", O_RDONLY|O_NONBLOCK|O_CLOEXEC|O_DIRECTORY) = 3</usr/lib>`)
		rig.add(rig.pid, `openat(AT_FDCWD, "/usr/share", O_RDONLY|O_NONBLOCK|O_CLOEXEC|O_DIRECTORY) = 4</usr/share>`)
		rig.add(rig.pid, `getdents64(4</usr/share>, 0x55d0 /* 40 entries */, 32768) = 1280`)
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 1 || len(settlement.Refused) != 0 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	got := rig.entries(test, build.NameKey)
	for _, want := range []string{
		"system /lib/x86_64-linux-gnu/libadamic-absent.so.1",
		"system directory /usr/bin",
		"system directory /usr/lib",
		"system /usr/share",
	} {
		if !slices.Contains(got, want) {
			test.Fatalf("the read set %q doesn't name %q", got, want)
		}
	}
	for _, unwanted := range []string{"system /usr/bin", "system /usr/lib", "system directory /usr/share"} {
		if slices.Contains(got, unwanted) {
			test.Fatalf("the read set %q names %q", got, unwanted)
		}
	}
}

// Tracked looks for each directory's .git as keying, as it lists the repository: a traced build that asks Tracked of a
// directory (tracked.PathsUnder's walk of the tree) never reads .git, which no key can name (home-5's dry run, Oct 11,
// where tracked.Git's own look refused cssnumbers and cssstrings). Mutant: the look outside keying.
// Not parallel: newRig, and statGit.
func TestTrackedLooksForGitAsKeying(test *testing.T) {
	rig := newRig(test)
	write(test, rig.root, "source/deeper/c.c", "int c;\n")
	gitIn(test, rig.root, "add", ".")
	gitIn(test, rig.root, "commit", "-q", "-m", "deeper")
	forgetTracked()
	var looks []string
	var unkeyed []string
	original := statGit
	statGit = func(name string) (os.FileInfo, error) {
		looks = append(looks, name)
		if keyingNow.Load() == 0 {
			unkeyed = append(unkeyed, name)
		}
		return original(name)
	}
	test.Cleanup(func() { statGit = original })
	if !Tracked(rig.root, filepath.Join(rig.root, "source", "deeper", "c.c"), false) {
		test.Fatal("a committed file isn't tracked")
	}
	if len(looks) < 3 || len(unkeyed) != 0 {
		test.Fatalf("looked for .git at %q; outside keying at %q", looks, unkeyed)
	}
}

// A family of products that read one another and the same directories is valued with each tree entry read once per
// Settle, not once per pass: 8 products, each reading the ones built before it and listing source, read the tree's
// few entries a handful of times, where a pass each read them 8 times over (home-5's dry run, Oct 11: css's PostCSS
// answers settled for over 20 minutes). The held values go when Settle ends. Mutant: Settle holds nothing.
// Not parallel: newRig.
func TestAFamilySettlesReadingTheTreeOnce(test *testing.T) {
	rig := newRig(test)
	const members = 8
	var products []string
	for index := range members {
		products = append(products, Product(
			test,
			Inputs{Name: fmt.Sprintf("member%d", index), Files: []string{"source"}},
			building(fmt.Sprint(index)),
		))
	}
	built := rig.built(test)
	for index := range members {
		child := rig.pid + 1 + index
		rig.add(rig.pid, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, child)
		rig.marker(child, "build-begin", built[fmt.Sprintf("member%d", index)].Build)
		rig.open(child, "source/a.c")
		rig.list(child, "source")
		for before := range index {
			rig.open(child, filepath.Join(products[before], "product"))
		}
		rig.marker(child, "build-end", built[fmt.Sprintf("member%d", index)].Build)
		rig.add(child, "+++ exited with 0 +++")
	}
	read := treeValuesRead.Load()
	if settlement := rig.settle(test); len(settlement.Settled) != members {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	if read = treeValuesRead.Load() - read; read > 12 {
		test.Fatalf(
			"settling %d products read %d tree values; the tree's few entries should each be read once",
			members,
			read,
		)
	}
	if settledTree.Load() != nil {
		test.Fatal("the tree's values are still held after Settle")
	}
}

// The census log (ADAMIC_BUILD_LOG) is buildcache's own bookkeeping, as the trace's journal is: a build that reads or
// writes it is keyed without it, wherever it lives (Planner's shape B proof on Cloud, Oct 11: a build tree's log under
// the home directory refused two estree products). Mutant: the log classed by where it is (here, a temporary file the
// run didn't make).
// Not parallel: newRig.
func TestTheCensusLogIsNoInput(test *testing.T) {
	rig := newRig(test)
	log := os.Getenv("ADAMIC_BUILD_LOG")
	write(test, filepath.Dir(log), filepath.Base(log), "build earlier 0123456789ab hit 0.01\n")
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() {
		rig.open(rig.pid, "source/a.c")
		rig.open(rig.pid, log)
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 1 || len(settlement.Refused) != 0 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	for _, entry := range rig.entries(test, build.NameKey) {
		if strings.Contains(entry, filepath.Base(log)) {
			test.Fatalf("the read set names the census log: %s", entry)
		}
	}
}

// declaredDriftByScan is declaredDrift as it was, meeting every entry for every read: what it says is the rule.
func declaredDriftByScan(declared, reads []string) *drift {
	if len(declared) == 0 {
		return nil
	}
	covered := func(name, entry string) bool {
		return name == entry || strings.HasPrefix(name, strings.TrimSuffix(entry, "/")+"/")
	}
	result := &drift{}
	read := map[string]bool{}
	for _, name := range reads {
		declaredHere := false
		for _, entry := range declared {
			if covered(name, entry) {
				declaredHere, read[entry] = true, true
			}
		}
		if !declaredHere && name != "." {
			result.Undeclared++
			result.UndeclaredPaths = append(result.UndeclaredPaths, name)
		}
	}
	for _, entry := range declared {
		if !read[entry] && !unkeyed(entry) {
			result.Unread++
			result.UnreadPaths = append(result.UnreadPaths, entry)
		}
	}
	sort.Strings(result.UndeclaredPaths)
	sort.Strings(result.UnreadPaths)
	result.UndeclaredPaths, result.UnreadPaths = result.UndeclaredPaths[:min(
		20,
		len(result.UndeclaredPaths),
	)], result.UnreadPaths[:min(20, len(result.UnreadPaths))]
	return result
}

// The declared drift says what it said when it met every entry for every read, on the entries and reads that bend the
// rule (a directory with and without its slash, a name that only starts like an entry, the root, absolute paths), and
// does it at tsprinter's size in a moment: 76,958 reads against 75,696 entries settled for over 20 minutes on home-6's
// dry run (Oct 11). Mutants: an entry with a slash covering itself; an entry covering a name it only starts like.
func TestTheDeclaredDriftIsTheScansAtAnySize(test *testing.T) {
	test.Parallel()
	cases := []struct{ declared, reads []string }{
		{[]string{"a", "a/", "a/b", "ab", ".", "", "/", "/abs", "c/d/"}, []string{
			"a",
			"a/b",
			"a/b/c",
			"ab",
			"ab/x",
			"abc",
			".",
			"c",
			"c/d",
			"c/d/e",
			"/abs",
			"/abs/x",
			"/other",
			"x/y",
		}},
		{[]string{"internal/x/"}, []string{"internal/x", "internal/x/y.go", "internal/xy/z.go"}},
		{[]string{"go.mod", "go.sum"}, []string{"go.mod"}},
	}
	var declared []string
	var reads []string
	for index := range 300 {
		declared = append(declared, fmt.Sprintf("d%d/f%d.go", index%17, index), fmt.Sprintf("d%d/", index%23))
		reads = append(
			reads,
			fmt.Sprintf("d%d/f%d.go", index%19, index),
			fmt.Sprintf("d%d/sub/f%d.go", index%29, index),
			fmt.Sprintf("e%d", index),
		)
	}
	cases = append(cases, struct{ declared, reads []string }{declared, reads})
	for _, each := range cases {
		if got, want := declaredDrift(
			each.declared,
			each.reads,
		), declaredDriftByScan(each.declared, each.reads); !reflect.DeepEqual(got, want) {
			test.Fatalf("declared %q, reads %q:\ngot  %+v\nwant %+v", each.declared, each.reads, got, want)
		}
	}
	declared, reads = nil, nil
	for index := range 76_000 {
		declared = append(declared, fmt.Sprintf("corpus/%d/%d.ts", index%400, index))
		reads = append(reads, fmt.Sprintf("corpus/%d/%d.ts", index%400, index+index%2))
	}
	started := time.Now()
	declaredDrift(declared, reads)
	// Timing assertion: the bound is the claim, and 3 s parts the two shapes on a busy machine: meeting every entry
	// for every read is 76,000 squared steps, over 20 minutes on home-6, while each read here climbs its own few
	// directories.
	if took := time.Since(started); took > 3*time.Second {
		test.Fatalf("76,000 reads against 76,000 entries took %v", took)
	}
}

// The drift's sample of undeclared and unread paths is the first 20 of all of them, sorted, however the reads arrive:
// they come from a map, so a sample cut before it was sorted named other paths each run (Loom, Oct 11). Mutant: the
// sample cut before sorting.
func TestTheDriftSamplesTheSameTwentyPathsInAnyOrder(test *testing.T) {
	test.Parallel()
	var declared []string
	var reads []string
	for index := range 50 {
		declared = append(declared, fmt.Sprintf("declared/%02d.go", index))
		reads = append(reads, fmt.Sprintf("undeclared/%02d.go", index))
	}
	var wantUndeclared []string
	var wantUnread []string
	for index := range 20 {
		wantUndeclared = append(wantUndeclared, fmt.Sprintf("undeclared/%02d.go", index))
		wantUnread = append(wantUnread, fmt.Sprintf("declared/%02d.go", index))
	}
	for permutation := range 8 {
		shuffled := func(paths []string) []string {
			reordered := slices.Clone(paths)
			rand.New(rand.NewPCG(uint64(permutation), 1)).Shuffle(
				len(reordered),
				func(left, right int) { reordered[left], reordered[right] = reordered[right], reordered[left] },
			)
			return reordered
		}
		got := declaredDrift(shuffled(declared), shuffled(reads))
		if got.Undeclared != 50 ||
			got.Unread != 50 ||
			!slices.Equal(got.UndeclaredPaths, wantUndeclared) ||
			!slices.Equal(got.UnreadPaths, wantUnread) {
			test.Fatalf("permutation %d: %+v", permutation, got)
		}
	}
}

// The settlement holds the command's own exit as the trace records it, for cmd/traced to read when strace's own status
// is strace's, not the command's. A child's exit is never the command's. Mutant: any process's exit taken.
// Not parallel: newRig.
func TestTheSettlementHoldsTheCommandsExit(test *testing.T) {
	for _, each := range []struct {
		lines  []string
		exited bool
		status int
	}{
		{[]string{"command +++ exited with 0 +++"}, true, 0},
		{[]string{"command +++ exited with 2 +++"}, true, 2},
		{[]string{"child +++ exited with 7 +++"}, false, -1},
		{[]string{"command +++ killed by SIGKILL +++"}, false, -1},
		{nil, false, -1},
	} {
		rig := newRig(test)
		child := rig.pid + 1
		rig.open(rig.pid, "source/a.c")
		rig.add(rig.pid, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, child)
		rig.open(child, "source/b.c")
		for _, line := range each.lines {
			rig.lines = append(
				rig.lines,
				strings.NewReplacer("command", fmt.Sprint(rig.pid), "child", fmt.Sprint(child)).Replace(line),
			)
		}
		settlement := rig.settle(test)
		if settlement.CommandExited != each.exited || each.exited && settlement.CommandStatus != each.status {
			test.Fatalf(
				"%q: exited %v with %d, want %v with %d",
				each.lines,
				settlement.CommandExited,
				settlement.CommandStatus,
				each.exited,
				each.status,
			)
		}
	}
}

// A reader is keyed by the bytes it read of another product, not by the key they're under: when a second settlement of
// the other product records the union of both read sets, its key moves and its bytes don't, and the reader still finds
// its product (home-7's dry run, Oct 11: 6 products went stale this way). New bytes still miss it, which
// TestAProductReadingAnotherIsKeyedByItsKey holds. Mutant: a product read valued by its key.
// Not parallel: newRig.
func TestAReaderOutlivesItsInputsKeyMoving(test *testing.T) {
	rig := newRig(test)
	header := Inputs{Name: "header", Files: []string{"include"}}
	headerProduct := Product(test, header, building("header"))
	Product(test, port, func(directory string) error {
		content, readError := os.ReadFile(filepath.Join(headerProduct, "product"))
		if readError != nil {
			return readError
		}
		return os.WriteFile(filepath.Join(directory, "product"), append(content, " and port"...), 0o644)
	})
	built := rig.built(test)
	rig.window(built["header"].Build, func() {
		rig.open(rig.pid, "include/x.h")
		rig.write(rig.pid, filepath.Join(headerProduct, "product"))
	})
	rig.window(built["port"].Build, func() {
		rig.open(rig.pid, filepath.Join(headerProduct, "product"))
		rig.open(rig.pid, "source/a.c")
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 2 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	before, readingError := reading(test, header)
	if readingError != nil {
		test.Fatal(readingError)
	}
	if _, readingError := reading(test, port); readingError != nil {
		test.Fatalf("port before header's key moved: %v", readingError)
	}
	// Another settlement of header that also read notes.txt: the union of the two sets, under a new key, the same
	// bytes.
	set := readSet{Entries: sortedEntries([]readEntry{
		{Kind: "content", Path: "include/x.h"},
		{Kind: "content", Path: "notes.txt"},
		{Kind: "content", Path: "go.mod"},
		{Kind: "settings", Path: "binary"},
	})}
	_, evaluated, _, recordUnionError := recordUnion(rig.root, rig.cache, built["header"].NameKey, "header", set, func(
		key string,
	) string {
		moved := filepath.Join(rig.cache, key)
		if createDirectoryError := os.MkdirAll(moved, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		content, readError := os.ReadFile(filepath.Join(before, "product"))
		if readError != nil {
			test.Fatal(readError)
		}
		write(test, moved, "product", string(content))
		return moved
	})
	if recordUnionError != nil {
		test.Fatal(recordUnionError)
	}
	if after, readingError := reading(
		test,
		header,
	); readingError != nil || after == before || after != filepath.Join(rig.cache, evaluated.key) {
		test.Fatalf("header's key didn't move: %s, then %s (%v)", before, after, readingError)
	}
	if _, readingError := reading(test, port); readingError != nil {
		test.Fatalf("port, whose header's key moved and bytes didn't, read as %v", readingError)
	}
}

// A product's digest is its bytes wherever it sits: the same files in another directory digest the same, and a
// file's content, its executable bit or a link's target each move it. A later process reads it from beside the
// product, and one reached through a link is its bytes too. Mutants: the executable bit left out; the digest naming its
// directory.
func TestAProductsDigestIsItsBytes(test *testing.T) {
	test.Parallel()
	product := func(executable bool, content, target string) string {
		directory := filepath.Join(test.TempDir(), strings.Repeat("ab", 32))
		write(test, directory, "bin/tool", content)
		mode := os.FileMode(0o644)
		if executable {
			mode = 0o755
		}
		if changeModeError := os.Chmod(filepath.Join(directory, "bin/tool"), mode); changeModeError != nil {
			test.Fatal(changeModeError)
		}
		if symlinkError := os.Symlink(target, filepath.Join(directory, "current")); symlinkError != nil {
			test.Fatal(symlinkError)
		}
		return directory
	}
	digest := func(directory string) string {
		test.Helper()
		value, productDigestError := productDigest(directory)
		if productDigestError != nil {
			test.Fatal(productDigestError)
		}
		return value
	}
	base := digest(product(true, "tool", "bin/tool"))
	if again := digest(product(true, "tool", "bin/tool")); again != base {
		test.Fatalf("the same files elsewhere digest %s, then %s", base, again)
	}
	for name, other := range map[string]string{
		"content":        product(true, "tool 2", "bin/tool"),
		"executable bit": product(false, "tool", "bin/tool"),
		"link target":    product(true, "tool", "bin"),
	} {
		if digest(other) == base {
			test.Errorf("a product differing in its %s digests the same", name)
		}
	}
	kept := product(true, "tool", "bin/tool")
	digest(kept)
	productDigests.Delete(kept)
	if writeError := os.WriteFile(kept+".digest", []byte(strings.Repeat("c", 64)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if got := digest(kept); got != strings.Repeat("c", 64) {
		test.Fatalf("a later process hashed again rather than read %s.digest: %s", filepath.Base(kept), got)
	}
	// A product reached through a link, as a runner's unit cache links one from the box's shared products, digests as
	// its bytes. Mutant: the link walked as itself.
	linked := filepath.Join(test.TempDir(), strings.Repeat("ab", 32))
	if symlinkError := os.Symlink(product(true, "tool", "bin/tool"), linked); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	if got := digest(linked); got != base {
		test.Fatalf("a product reached through a link digests %s, its bytes %s", got, base)
	}
}

// A run that finds a product already built reports it, found, under the key it was found by: a test's products are
// the ones it settled and the ones it found (Planner's step 5 proof on Home, Oct 11: a tree that counted only
// settlements lost every product its tests found). One this run built itself is its settlement's line, never found
// too. Mutant: found products left out of the report.
// Not parallel: newRig.
func TestTheReportNamesWhatTheRunFound(test *testing.T) {
	rig := newRig(test)
	header := Inputs{Name: "header", Files: []string{"include"}}
	Product(test, header, building("header"))
	rig.window(rig.built(test)["header"].Build, func() { rig.open(rig.pid, "include/x.h") })
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	file, loadReadsError := loadReads(rig.cache, NameKey(rig.root, header))
	if loadReadsError != nil || len(file.Sets) == 0 {
		test.Fatalf("header's read sets: %+v, %v", file, loadReadsError)
	}
	rig.retrace(test, "found")
	Product(test, header, building("never built: found"))
	Product(test, port, building("port"))
	rig.window(rig.built(test)["port"].Build, func() { rig.open(rig.pid, "source/a.c") })
	reports := rig.settle(test).Reports
	var found []Report
	var settled []Report
	for _, report := range reports {
		switch report.Outcome {
		case ReportFound:
			found = append(found, report)
		case ReportSettled:
			settled = append(settled, report)
		}
	}
	if len(found) != 1 ||
		found[0].Name != "header" ||
		found[0].Key != file.Sets[0].Key ||
		len(settled) != 1 ||
		settled[0].Name != "port" {
		test.Fatalf("the report is %+v; want header found under %s and port settled", reports, file.Sets[0].Key[:12])
	}
}

// A run that finds a product whole reports, found, each product the set that found it reads, through theirs in turn: a
// runner values that set, each upstream's set in turn, and needs each one's read set and product (#mmpt615, 2e95d29e's
// void: tsprinter's mutant corpora were found whole, their Go oracle was never named, so no tree shipped it). Here port
// reads header, which reads base. Found in the cache or fetched from the store, the same. Mutants: the upstreams valued
// and never journaled; only a set's own upstreams named, never theirs; a fetch journaling its key's upstreams as none.
// Not parallel: newRig.
func TestARunThatFindsAProductNamesWhatItsSetReads(test *testing.T) {
	rig := newRig(test)
	base := Inputs{Name: "base", Files: []string{"source"}}
	header := Inputs{Name: "header", Files: []string{"include"}}
	reading := func(upstream string) func(string) error {
		return func(directory string) error {
			content, readError := os.ReadFile(filepath.Join(upstream, "product"))
			if readError != nil {
				return readError
			}
			return os.WriteFile(filepath.Join(directory, "product"), append(content, " and more"...), 0o644)
		}
	}
	baseProduct := Product(test, base, building("base"))
	headerProduct := Product(test, header, reading(baseProduct))
	built := rig.built(test)
	rig.window(built["base"].Build, func() {
		rig.open(rig.pid, "source/b.c")
		rig.write(rig.pid, filepath.Join(baseProduct, "product"))
	})
	rig.window(built["header"].Build, func() {
		rig.open(rig.pid, filepath.Join(baseProduct, "product"))
		rig.open(rig.pid, "include/x.h")
		rig.write(rig.pid, filepath.Join(headerProduct, "product"))
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 2 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	// port is built by a run of its own that finds header, so its set reads header alone, never base beside it.
	rig.retrace(test, "port")
	headerFound := Product(test, header, building("never built: found"))
	Product(test, port, reading(headerFound))
	built["port"] = rig.built(test)["port"]
	rig.window(built["port"].Build, func() {
		rig.open(rig.pid, filepath.Join(headerFound, "product"))
		rig.open(rig.pid, "source/a.c")
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("port: settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	if entries := rig.entries(
		test,
		built["port"].NameKey,
	); slices.Contains(entries, "product "+built["base"].NameKey) ||
		!slices.Contains(entries, "product "+built["header"].NameKey) {
		test.Fatalf("port's set reads %q; want header's product and never base's", entries)
	}
	keys := map[string]string{}
	for _, name := range []string{"base", "header"} {
		file, loadReadsError := loadReads(rig.cache, built[name].NameKey)
		if loadReadsError != nil || len(file.Sets) == 0 {
			test.Fatalf("%s's read sets: %+v, %v", name, file, loadReadsError)
		}
		keys[name] = file.Sets[0].Key
	}
	foundBy := func(trace string, product func()) map[string]string {
		test.Helper()
		rig.retrace(test, trace)
		product()
		found := map[string]string{}
		for _, report := range rig.settle(test).Reports {
			if report.Outcome == ReportFound {
				found[report.NameKey] = report.Key
			}
		}
		return found
	}
	found := foundBy("found", func() { Product(test, port, building("never built: found")) })
	if len(found) != 3 ||
		found[built["header"].NameKey] != keys["header"] ||
		found[built["base"].NameKey] != keys["base"] ||
		found[built["port"].NameKey] == "" {
		test.Fatalf(
			"the run found %v; want port, the header its set reads under %s, and the base header's reads under %s",
			found,
			keys["header"][:12],
			keys["base"][:12],
		)
	}
	// Fetched from the store under the key its set gives, the same: that set's upstreams are named.
	portKey := found[built["port"].NameKey]
	if renameError := os.Rename(
		filepath.Join(rig.cache, portKey),
		filepath.Join(test.TempDir(), portKey),
	); renameError != nil {
		test.Fatal(renameError)
	}
	store := &fakeStore{objects: map[string][]byte{}}
	server := httptest.NewServer(store)
	test.Cleanup(server.Close)
	test.Setenv("ADAMIC_BUILD_STORE", server.URL)
	test.Setenv("ADAMIC_BUILD_AUDIT", "0")
	store.put(test, portKey, map[string]string{"product": "base and more and more"})
	forgetHeldForLife()
	test.Cleanup(forgetHeldForLife)
	found = foundBy("fetched", func() { Product(test, port, building("never built: fetched")) })
	if len(found) != 3 ||
		found[built["header"].NameKey] != keys["header"] ||
		found[built["base"].NameKey] != keys["base"] ||
		found[built["port"].NameKey] != portKey ||
		len(store.reads) == 0 {
		test.Fatalf(
			"the run fetched port and found %v, after %d store reads; want port, header and base",
			found,
			len(store.reads),
		)
	}
}

// A build that looks for a product in the cache and doesn't find it read nothing: a pending product of this trace that
// isn't there, or a key with no product, is no entry and no refusal. Reading what is there of a product the run
// never built is still refused. Mutant: a missed lookup classed by its path.
// Not parallel: newRig.
func TestALookupInTheCacheThatMissedIsNoRead(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() {
		rig.open(rig.pid, "source/a.c")
		rig.missing(rig.pid, filepath.Join(rig.cache, "pending", filepath.Base(rig.trace), strings.Repeat("c2", 32)))
		rig.missing(rig.pid, filepath.Join(rig.cache, strings.Repeat("d3", 32), "product"))
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 1 || len(settlement.Refused) != 0 {
		test.Fatalf("lookups that missed: settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	rig.retrace(test, "read")
	Product(test, Inputs{Name: "reader", Files: []string{"source"}}, building("reader"))
	reader := rig.built(test)["reader"]
	rig.window(
		reader.Build,
		func() { rig.open(rig.pid, filepath.Join(rig.cache, strings.Repeat("e4", 32), "product")) },
	)
	if settlement := rig.settle(
		test,
	); len(settlement.Refused) != 1 || !strings.Contains(settlement.Refused[0], "unknown product") {
		test.Fatalf("a read of a product nobody built: settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
}

// The directories a module's go.mod and go.work replace modules with, as the recipe keys their go.mod and go.sum: a
// replaced module selects versions through its go.mod whether or not the binary links a package of it (#c2chyab).
// A versioned replacement names no directory. Mutant: the workspace's replacements left out.
func TestLocalReplacementsAreTheMainModulesAndTheWorkspaces(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	write(
		test,
		root,
		"go.mod",
		"module example.com/main\n\ngo 1.22\n\nreplace example.com/shim => ./shim\n\nreplace example.com/far => example.com/other v1.0.0\n",
	)
	write(test, root, "shim/go.mod", "module example.com/shim\n\ngo 1.22\n")
	write(test, root, "go.work", "go 1.22\n\nuse .\n\nreplace example.com/tool => ./tool\n")
	directories, localReplacementsError := localReplacements(root, root)
	if localReplacementsError != nil {
		test.Fatal(localReplacementsError)
	}
	want := []string{filepath.Join(root, "shim"), filepath.Join(root, "tool")}
	if !slices.Equal(directories, want) {
		test.Fatalf("replacements %q, want %q", directories, want)
	}
}

// A miss counts every differing entry by kind, the ones past the eighth it names included (Judge, #m5z9d6q): Loom's
// judge voids a miss as the box's only when every differing entry is a system file, so a tree file past the eighth
// must still show in the counts. Here eighteen system files differ, a tree file's content past the eighth, and a
// product last; one system file is unchanged.
func TestAMissCountsEveryDifferingEntryByKind(test *testing.T) {
	test.Parallel()
	var set readSet
	var values []string
	for index := range 21 {
		entry := readEntry{
			Kind:  "system",
			Path:  fmt.Sprintf("/usr/include/h%02d.h", index),
			Value: shortValue("recorded"),
		}
		switch index {
		case 15:
			entry.Kind, entry.Path = "content", "source/a.c"
		case 20:
			entry.Kind, entry.Path = "product", "0123abcd"
		}
		set.Entries = append(set.Entries, entry)
		values = append(values, "now")
	}
	values[3] = "recorded"
	got := changed(set, evaluation{key: "k", values: values})
	want := "20 of 21 entries it read differ from its newest traced build " +
		"(by kind: content 1, product 1, system 18): " +
		"system /usr/include/h00.h, system /usr/include/h01.h, system /usr/include/h02.h, system /usr/include/h04.h, " +
		"system /usr/include/h05.h, system /usr/include/h06.h, system /usr/include/h07.h, system /usr/include/h08.h, " +
		"and 12 more"
	if got != want {
		test.Fatalf("the miss reads\n%s\nwant\n%s", got, want)
	}
	// Eight or fewer are all named, with their counts still ahead of them.
	got = changed(readSet{Entries: set.Entries[14:17]}, evaluation{key: "k", values: values[14:17]})
	if want := "3 of 3 entries it read differ from its newest traced build (by kind: content 1, system 2): " +
		"system /usr/include/h14.h, content source/a.c, system /usr/include/h16.h"; got != want {
		test.Fatalf("the miss reads\n%s\nwant\n%s", got, want)
	}
}

// A dependency's ignored files stay in a recipe, since a build-constraint edit can compile one in, but not its ignored
// test files: another platform's _test.go is compiled into no binary but its own package's tests, which still key it.
// Mutants, each caught: a dependency's ignored test files kept; its other ignored files dropped; the package under
// test's ignored test files dropped.
// Not parallel: go list runs in the module.
func TestARecipeKeepsADependencysIgnoredFilesButNotItsIgnoredTests(test *testing.T) {
	root, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	other := "windows"
	if runtime.GOOS == "windows" {
		other = "linux"
	}
	for name, content := range map[string]string{
		"go.mod":                    "module example.com/ignored\n\ngo 1.22\n",
		"a/a.go":                    "package a\n\nfunc A() int { return 1 }\n",
		"a/a_" + other + ".go":      "package a\n\nfunc onOther() {}\n",
		"a/a_" + other + "_test.go": "package a\n",
		"a/a_test.go":               "package a\n",
		"cmd/b/main.go":             "package main\n\nimport \"example.com/ignored/a\"\n\nfunc main() { _ = a.A() }\n",
	} {
		write(test, root, name, content)
	}
	gitIn(test, root, "init", "-q")
	gitIn(test, root, "add", ".")
	gitIn(test, root, "commit", "-q", "-m", "module")
	forgetTracked()
	test.Setenv("GOWORK", "off")
	binary := recipeOf(root, journalEntry{Package: "example.com/ignored/cmd/b"})
	if binary.reason != "" {
		test.Fatal(binary.reason)
	}
	has := func(found recipe, path string) bool {
		return slices.Contains(found.entries, readEntry{Kind: "content", Path: path})
	}
	if !has(binary, "a/a_"+other+".go") || has(binary, "a/a_"+other+"_test.go") || has(binary, "a/a_test.go") {
		test.Fatalf(
			"cmd/b's recipe %+v: a's ignored file kept, its test files, ignored or not, left out",
			binary.entries,
		)
	}
	tests := recipeOf(root, journalEntry{Package: "example.com/ignored/a.test"})
	if tests.reason != "" || !has(tests, "a/a_"+other+"_test.go") || !has(tests, "a/a_test.go") {
		test.Fatalf("a's own tests' recipe %+v (%s) lacks its test files", tests.entries, tests.reason)
	}
}

// A recipe keys a linked package's directory by its non-test names (packageListingKind): a dependency's test file is
// compiled into no binary but its own package's tests (#c2chyab), so one added to a moves no key of cmd/b's, where
// internal/flow's new test file moved all 200 runtime archive keys on main 9ac2dc52, while a non-test .go file added
// there, ignored or not, still moves it. The package under test keeps every name, and so does a package with an embed
// pattern, which a new _test.go can match (Compiler's and Node's rulings). Mutants, each caught: the recipe's listing
// left whole for every package; the package listing valued as a whole one; the narrowing applied to every listing kind
// (the package under test's and the embedding package's listings then hold still); a package with an embed pattern
// narrowed; the package under test narrowed; a non-test .go file dropped by the narrowing too.
// Not parallel: go list runs in the module, and test.Setenv takes the trace and read modes away.
func TestARecipeListsADependencysDirectoryWithoutItsTestFiles(test *testing.T) {
	root, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	for name, content := range map[string]string{
		"go.mod":        "module example.com/listed\n\ngo 1.22\n",
		"a/a.go":        "package a\n\nfunc A() int { return 1 }\n",
		"a/a_test.go":   "package a\n",
		"e/e.go":        "package e\n\nimport \"embed\"\n\n//go:embed *.txt\nvar Data embed.FS\n",
		"e/data.txt":    "data\n",
		"cmd/b/main.go": "package main\n\nimport (\n\t\"example.com/listed/a\"\n\t\"example.com/listed/e\"\n)\n\nfunc main() { _, _ = a.A(), e.Data }\n",
	} {
		write(test, root, name, content)
	}
	gitIn(test, root, "init", "-q")
	gitIn(test, root, "add", ".")
	gitIn(test, root, "commit", "-q", "-m", "module")
	forgetTracked()
	test.Setenv("GOWORK", "off")
	// Each value read afresh: a trace or read mode holds what it values for the process's life (heldForLife).
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	test.Setenv("ADAMIC_BUILD_CACHE", "")
	binary := recipeOf(root, journalEntry{Package: "example.com/listed/cmd/b"})
	tests := recipeOf(root, journalEntry{Package: "example.com/listed/a.test"})
	if binary.reason != "" || tests.reason != "" {
		test.Fatalf("cmd/b's recipe: %s; a's tests' recipe: %s", binary.reason, tests.reason)
	}
	dependency, embedding, under := readEntry{
		Kind: packageListingKind,
		Path: "a",
	}, readEntry{Kind: "listing", Path: "e"}, readEntry{Kind: "listing", Path: "a"}
	if !slices.Contains(binary.entries, dependency) || slices.Contains(binary.entries, under) {
		test.Errorf(
			"cmd/b's recipe keys its dependency a's directory as %+v, want %+v alone",
			binary.entries,
			dependency,
		)
	}
	if !slices.Contains(binary.entries, embedding) ||
		slices.Contains(binary.entries, readEntry{Kind: packageListingKind, Path: "e"}) {
		test.Errorf(
			"cmd/b's recipe keys e, whose go:embed can match a new file, as %+v, want %+v alone",
			binary.entries,
			embedding,
		)
	}
	if !slices.Contains(tests.entries, under) || slices.Contains(tests.entries, dependency) {
		test.Errorf("a's tests' recipe keys a's own directory as %+v, want %+v alone", tests.entries, under)
	}
	valued := func(entry readEntry) string {
		test.Helper()
		forgetTracked()
		value, treeEntryValueError := treeEntryValue(root, "", entry)
		if treeEntryValueError != nil {
			test.Fatalf("%s %s: %v", entry.Kind, entry.Path, treeEntryValueError)
		}
		return value
	}
	committed := func(name, content string) {
		test.Helper()
		write(test, root, name, content)
		gitIn(test, root, "add", name)
	}
	before := map[readEntry]string{dependency: valued(dependency), embedding: valued(embedding), under: valued(under)}
	committed("a/b_test.go", "package a\n")
	if now := valued(dependency); now != before[dependency] {
		test.Errorf(
			"a test file added to cmd/b's dependency a moved its package listing from %s to %s",
			before[dependency],
			now,
		)
	}
	if now := valued(under); now == before[under] {
		test.Errorf("a test file added to a left the listing a's own tests key at %s", now)
	}
	committed("e/e_test.go", "package e\n")
	if now := valued(embedding); now == before[embedding] {
		test.Errorf("a test file added to e, whose go:embed pattern can match one, left its listing at %s", now)
	}
	// Every Go source name but a _test.go one still counts: a non-test .go file, and one a build constraint leaves out.
	// A file go never compiles and a testdata directory count for nothing (TestADependencysMarkdownFileMovesNoKey,
	// TestADependencysSubdirectoryMovesNoKey).
	for name, content := range map[string]string{
		"a/b.go":       "package a\n",
		"a/b_never.go": "//go:build never\n\npackage a\n",
	} {
		previous := valued(dependency)
		committed(name, content)
		if now := valued(dependency); now == previous {
			test.Errorf("%s added to cmd/b's dependency a left its package listing at %s", name, now)
		}
	}
}

// A directory a build's own code listed, read by a traced readdir, is keyed by every name it holds, its test files
// included: only the recipe's package listing leaves them out (packageListingKind). Mutant: the narrowing applied to
// every listing kind, so a test file added where the build listed is a hit.
// Not parallel: newRig.
func TestATracedListingCountsTestFiles(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() { rig.list(rig.pid, "source") })
	if settlement := rig.settle(test); len(settlement.Settled) != 1 || len(settlement.Refused) != 0 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	if entries := rig.entries(test, build.NameKey); !slices.Contains(entries, "listing source") {
		test.Fatalf("the read set %q doesn't list source", entries)
	}
	product, readingError := reading(test, port)
	if readingError != nil {
		test.Fatalf("the tree it settled on missed: %v", readingError)
	}
	write(test, rig.root, "source/c_test.go", "package source\n")
	gitIn(test, rig.root, "add", "source/c_test.go")
	forgetTracked()
	if found, readingError := reading(
		test,
		port,
	); !errors.Is(readingError, ErrNotBuilt) || !strings.Contains(readingError.Error(), "listing source") {
		test.Fatalf(
			"a test file added where the build listed found %q (settled %s), %v; want a miss naming listing source",
			found,
			product,
			readingError,
		)
	}
}

// listedRecipe is the recipe of pkg's binary in a module of its own, files committed at a temporary root, and the root.
// Each tree value is read afresh: a trace or read mode holds what it values for the process's life (heldForLife). Its
// callers aren't parallel: go list runs in the module, and test.Setenv takes the trace and read modes away.
func listedRecipe(test *testing.T, files map[string]string, packagePath string) (string, recipe) {
	test.Helper()
	root, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	for name, content := range files {
		write(test, root, name, content)
	}
	gitIn(test, root, "init", "-q")
	gitIn(test, root, "add", ".")
	gitIn(test, root, "commit", "-q", "-m", "module")
	forgetTracked()
	test.Setenv("GOWORK", "off")
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	test.Setenv("ADAMIC_BUILD_CACHE", "")
	found := recipeOf(root, journalEntry{Package: packagePath})
	if found.reason != "" {
		test.Fatalf("%s's recipe: %s", packagePath, found.reason)
	}
	return root, found
}

// listingMoves says whether adding name, tracked, to the tree at root moves entry's value, and with it the key of every
// product whose read set holds it: a read set isn't recomputed on a later tree, so the entry is all that can see it.
func listingMoves(test *testing.T, root string, entry readEntry, name, content string) bool {
	test.Helper()
	valued := func() string {
		test.Helper()
		forgetTracked()
		value, treeEntryValueError := treeEntryValue(root, "", entry)
		if treeEntryValueError != nil {
			test.Fatalf("%s %s: %v", entry.Kind, entry.Path, treeEntryValueError)
		}
		return value
	}
	before := valued()
	write(test, root, name, content)
	gitIn(test, root, "add", name)
	return valued() != before
}

// listedModuleFiles is a module whose cmd/b links a, a plain package, and e, one with an embed pattern.
var listedModuleFiles = map[string]string{
	"go.mod":        "module example.com/listed\n\ngo 1.22\n",
	"a/a.go":        "package a\n\nfunc A() int { return 1 }\n",
	"e/e.go":        "package e\n\nimport \"embed\"\n\n//go:embed *.txt\nvar Data embed.FS\n",
	"e/data.txt":    "data\n",
	"cmd/b/main.go": "package main\n\nimport (\n\t\"example.com/listed/a\"\n\t\"example.com/listed/e\"\n)\n\nfunc main() { _, _ = a.A(), e.Data }\n",
}

// A markdown file added to a linked package's directory moves no key of a binary linking it: go/build never takes a .md
// into a package, yet adding internal/flow/generator_trace.mutants.md moved all 181 runtime archive keys, their bytes
// equal (fix 1b). Nor does a name whose extension is a source one in another case only (.C), since go/build matches
// extensions case-sensitively. Mutants, each caught: the package listing naming every non-test name again (fix 1's);
// packageSourceExtensions matched without regard to case.
// Not parallel: listedRecipe.
func TestADependencysMarkdownFileMovesNoKey(test *testing.T) {
	root, binary := listedRecipe(test, listedModuleFiles, "example.com/listed/cmd/b")
	dependency := readEntry{Kind: packageListingKind, Path: "a"}
	if !slices.Contains(binary.entries, dependency) {
		test.Fatalf("cmd/b's recipe %+v lacks %+v", binary.entries, dependency)
	}
	for name, content := range map[string]string{"a/notes.md": "# Notes\n", "a/shout.C": "int shout;\n"} {
		if listingMoves(test, root, dependency, name, content) {
			test.Errorf("%s added to cmd/b's dependency a moved its package listing", name)
		}
	}
}

// Every Go source file added to a linked package's directory still moves the key of a binary linking it, by its
// extension alone: a non-test .go file, a C file (go/build's CFiles), and a .go file a build constraint leaves out,
// which an edit of the constraint compiles in without moving any other entry. So does a go.mod, which makes the
// directory a module of its own, so go list would load another package there. Mutants, each caught: .go dropped from
// packageSourceExtensions; .c dropped from it; the package listing filtered by what the build context matches
// (go/build's own MatchFile) instead of by extension, which drops the ignored file; go.mod dropped from packageSource.
// Not parallel: listedRecipe.
func TestADependencysGoSourceFilesMoveItsKey(test *testing.T) {
	root, binary := listedRecipe(test, listedModuleFiles, "example.com/listed/cmd/b")
	dependency := readEntry{Kind: packageListingKind, Path: "a"}
	if !slices.Contains(binary.entries, dependency) {
		test.Fatalf("cmd/b's recipe %+v lacks %+v", binary.entries, dependency)
	}
	for _, added := range []struct{ name, content string }{
		{"a/b.go", "package a\n"},
		{"a/c.c", "int c;\n"},
		{"a/ignored.go", "//go:build ignore\n\npackage a\n"},
		{"a/go.mod", "module example.com/separate\n\ngo 1.22\n"},
	} {
		if !listingMoves(test, root, dependency, added.name, added.content) {
			test.Errorf("%s added to cmd/b's dependency a left its package listing as it was", added.name)
		}
	}
}

// A markdown file added to a linked package with an embed pattern still moves the key of a binary linking it: a pattern
// can match any name, so the package keeps its whole listing, though *.txt matches no .md. Mutants, each caught: the
// embed pattern's exception dropped from recipeEntries (e narrowed); the narrowing applied to every listing kind.
// Not parallel: listedRecipe.
func TestAnEmbeddingDependencysMarkdownFileMovesItsKey(test *testing.T) {
	root, binary := listedRecipe(test, listedModuleFiles, "example.com/listed/cmd/b")
	embedding := readEntry{Kind: "listing", Path: "e"}
	if !slices.Contains(binary.entries, embedding) ||
		slices.Contains(binary.entries, readEntry{Kind: packageListingKind, Path: "e"}) {
		test.Fatalf(
			"cmd/b's recipe keys e, whose go:embed can match a new file, as %+v, want %+v alone",
			binary.entries,
			embedding,
		)
	}
	if !listingMoves(test, root, embedding, "e/notes.md", "# Notes\n") {
		test.Error(
			"a markdown file added to e, whose go:embed pattern can match a new name, left its listing as it was",
		)
	}
}

// A markdown file added to the package under test's directory still moves its own test binary's key: its listing is
// the whole one, every name counted. Mutants, each caught: the package under test narrowed in recipeEntries; the
// narrowing applied to every listing kind.
// Not parallel: listedRecipe.
func TestThePackageUnderTestsMarkdownFileMovesItsKey(test *testing.T) {
	root, tests := listedRecipe(test, listedModuleFiles, "example.com/listed/a.test")
	under := readEntry{Kind: "listing", Path: "a"}
	if !slices.Contains(tests.entries, under) ||
		slices.Contains(tests.entries, readEntry{Kind: packageListingKind, Path: "a"}) {
		test.Fatalf("a's tests' recipe keys a's own directory as %+v, want %+v alone", tests.entries, under)
	}
	if !listingMoves(test, root, under, "a/notes.md", "# Notes\n") {
		test.Error("a markdown file added to a left the listing a's own tests key as it was")
	}
}

// A subdirectory added to a linked package's directory moves no key of a binary linking it, whatever it holds: a
// testdata directory, a directory of notes, or another package, which a binary links only once a .go file it compiles
// imports it, an edit keyed by content. Mutant: the package listing naming its subdirectories, with their trailing "/",
// again.
// Not parallel: listedRecipe.
func TestADependencysSubdirectoryMovesNoKey(test *testing.T) {
	root, binary := listedRecipe(test, listedModuleFiles, "example.com/listed/cmd/b")
	dependency := readEntry{Kind: packageListingKind, Path: "a"}
	if !slices.Contains(binary.entries, dependency) {
		test.Fatalf("cmd/b's recipe %+v lacks %+v", binary.entries, dependency)
	}
	for name, content := range map[string]string{
		"a/testdata/input.txt": "input\n",
		"a/docs/guide.md":      "# Guide\n",
		"a/nested/nested.go":   "package nested\n",
	} {
		if listingMoves(test, root, dependency, name, content) {
			test.Errorf("%s added to cmd/b's dependency a moved its package listing", name)
		}
	}
}

// A linked cgo package whose include path reaches into its own directory (`#cgo CFLAGS: -I${SRCDIR}/sub`) keeps its
// whole listing, so a header added under sub/ moves the key of a binary linking it: a header the include path reaches
// there can change what compiles, and the narrowed listing names no subdirectory. A package whose include path reaches
// only outside its directory stays narrowed. Every include-path option counts, not only -I: s's
// `-isystem ${SRCDIR}/sub`, the option and its path in two words, keeps s whole too. It needs go list to report the cgo
// flags, which it does only with cgo on, and skips, saying so, where no C compiler leaves cgo off. Mutants, each
// caught: the cgo include exception dropped from recipeEntries (c narrowed); any -I flag taken as reaching into the
// package (o kept whole); a flag read only as "-I" with its path in the next word (c narrowed); only -I read (s
// narrowed); CgoCFLAGS left undecoded (c narrowed).
// Not parallel: listedRecipe.
func TestACgoDependencysIncludedSubdirectoryMovesItsKey(test *testing.T) {
	files := map[string]string{
		"go.mod":            "module example.com/listed\n\ngo 1.22\n",
		"c/c.go":            "package c\n\n// #cgo CFLAGS: -I${SRCDIR}/sub\n// static int answer(void) { return 42; }\nimport \"C\"\n\nfunc Answer() int { return int(C.answer()) }\n",
		"o/o.go":            "package o\n\n// #cgo CFLAGS: -I${SRCDIR}/../include\n// static int other(void) { return 7; }\nimport \"C\"\n\nfunc Other() int { return int(C.other()) }\n",
		"s/s.go":            "package s\n\n// #cgo CFLAGS: -isystem ${SRCDIR}/sub\n// static int searched(void) { return 3; }\nimport \"C\"\n\nfunc Searched() int { return int(C.searched()) }\n",
		"include/outside.h": "#define OUTSIDE 1\n",
		"cmd/b/main.go":     "package main\n\nimport (\n\t\"example.com/listed/c\"\n\t\"example.com/listed/o\"\n\t\"example.com/listed/s\"\n)\n\nfunc main() { _, _, _ = c.Answer(), o.Other(), s.Searched() }\n",
	}
	root, binary := listedRecipe(test, files, "example.com/listed/cmd/b")
	command := toolchain.Command("go", "list", "-f", "{{.CgoCFLAGS}}", "example.com/listed/c")
	command.Dir = root
	flags, outputError := command.Output()
	if outputError != nil {
		test.Fatalf("go list of c's cgo flags: %v", outputError)
	}
	if !strings.Contains(string(flags), "-I") {
		test.Skipf(
			"go list reports no cgo flags for c (%s), so cgo is off here, as it is without a C compiler: the include exception has nothing to read",
			strings.TrimSpace(string(flags)),
		)
	}
	including := readEntry{Kind: "listing", Path: "c"}
	if !slices.Contains(binary.entries, including) ||
		slices.Contains(binary.entries, readEntry{Kind: packageListingKind, Path: "c"}) {
		test.Fatalf(
			"cmd/b's recipe keys c, whose cgo include path reaches c/sub, as %+v, want %+v alone",
			binary.entries,
			including,
		)
	}
	if outside := (readEntry{Kind: packageListingKind, Path: "o"}); !slices.Contains(binary.entries, outside) {
		test.Errorf(
			"cmd/b's recipe keys o, whose cgo include path reaches only outside it, as %+v, want %+v",
			binary.entries,
			outside,
		)
	}
	if !listingMoves(test, root, including, "c/sub/answer.h", "#define ANSWER 42\n") {
		test.Error("a header added under c/sub, which c's include path reaches, left c's listing as it was")
	}
	system := readEntry{Kind: "listing", Path: "s"}
	if !slices.Contains(binary.entries, system) ||
		slices.Contains(binary.entries, readEntry{Kind: packageListingKind, Path: "s"}) {
		test.Fatalf(
			"cmd/b's recipe keys s, whose -isystem include path reaches s/sub, as %+v, want %+v alone",
			binary.entries,
			system,
		)
	}
	if !listingMoves(test, root, system, "s/sub/system.h", "#define SYSTEM 3\n") {
		test.Error("a header added under s/sub, which s's -isystem include path reaches, left s's listing as it was")
	}
}

// TypeScript's JavaScript sys asks whether the file system is case-sensitive by looking for its own __filename with
// every letter's case swapped: a file node read, not a program it ran (#4gp2ytz, Compiler's find in stage3/api's
// typescript.js). That lookup is the file system's case, never an absolute path naming the checkout, so one tree at two
// checkout paths keys alike. Mutant that fails it: caseProbe asking only of programs run, so the swapped path is keyed
// absolute.
// Not parallel: newRig.
func TestACaseProbeOfAFileTheRunReadIsTheFileSystemsCase(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	read := filepath.Join(rig.root, "source/a.c")
	rig.window(build.Build, func() {
		rig.open(rig.pid, "source/a.c")
		rig.missing(rig.pid, swapCase(read))
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	entries := rig.entries(test, build.NameKey)
	if !slices.Contains(entries, "filesystem case") ||
		slices.ContainsFunc(entries, func(entry string) bool { return strings.HasPrefix(entry, "absolute ") }) {
		test.Fatalf("entries %q: want the file system's case, and no absolute path naming the checkout", entries)
	}
}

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

// Only the packages buildcache reviewed build lean (leanCallers): a lean build is keyed without what its caller read
// before it, so a caller that handed it bytes of its own would key it without them. A caller is any file that imports
// buildcache, under any name, a dot import too, and calls LeanProduct or LeanGet, buildcache's own subpackages included
// (Mentat's S3: a text match let an aliased import through). buildcache's own files are the reviewer, never a caller,
// and cohere is a module of its own, which can't import adamic's internal packages. Mutants: a caller added to the tree
// and not to leanCallers; one importing buildcache under another name.
func TestOnlyReviewedPackagesBuildLean(test *testing.T) {
	test.Parallel()
	root := repositoryRootForTest(test)
	callers := leanCallersIn(test, root)
	for _, caller := range callers {
		if !slices.ContainsFunc(
			leanCallers,
			func(reviewed leanCaller) bool { return reviewed.packageDirectory == caller },
		) {
			test.Errorf("%s builds lean, and isn't one of buildcache's reviewed lean callers %v", caller, leanCallers)
		}
	}
	if !slices.Contains(callers, "internal/native/runtimeproducts") {
		test.Fatalf("lean callers found: %v; want runtimeproducts among them", callers)
	}
	aliased := test.TempDir()
	write(
		test,
		aliased,
		"caller/aliased.go",
		"package caller\n\nimport cache \"github.com/system-inc/adamic/internal/buildcache\"\n\nvar _, _ = cache.LeanGet(cache.Inputs{}, nil)\n",
	)
	write(
		test,
		aliased,
		"dotted/dotted.go",
		"package dotted\n\nimport . \"github.com/system-inc/adamic/internal/buildcache\"\n\nvar _, _ = LeanGet(Inputs{}, nil)\n",
	)
	write(
		test,
		aliased,
		"plain/plain.go",
		"package plain\n\nimport \"github.com/system-inc/adamic/internal/buildcache\"\n\nvar _, _ = buildcache.Get(buildcache.Inputs{}, nil)\n",
	)
	if found := leanCallersIn(test, aliased); !slices.Equal(found, []string{"caller", "dotted"}) {
		test.Errorf("lean callers by an alias and a dot import: %v; want caller and dotted", found)
	}
	if findings := handedBuildsIn(test, root); len(findings) != 0 {
		test.Errorf("a LeanProductOf build isn't a top-level function of its package, named: %q", findings)
	}
}

// A LeanProductOf build is a top-level function of its package, by name, never a function literal, a variable or a
// method value (#zb9268t, Node's ruling): so it takes nothing from its caller but what it's handed, and leancensus'
// package-variable rule covers what it reads. The rule is the argument's syntax alone. Mutants that each fail it: a
// literal let through; a package variable holding a function let through; a top-level function refused.
func TestALeanProductOfBuildIsATopLevelFunctionByName(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	const header = "package %s\n\nimport \"github.com/system-inc/adamic/internal/buildcache\"\n\n"
	for name, body := range map[string]string{
		"named":    "func build(buildcache.Handed, string) error { return nil }\n\nvar _ = buildcache.LeanProductOf(nil, buildcache.Handed{}, build)\n",
		"literal":  "var _ = buildcache.LeanProductOf(nil, buildcache.Handed{}, func(buildcache.Handed, string) error { return nil })\n",
		"variable": "var build = func(buildcache.Handed, string) error { return nil }\n\nvar _ = buildcache.LeanProductOf(nil, buildcache.Handed{}, build)\n",
		"method":   "type maker struct{}\n\nfunc (maker) build(buildcache.Handed, string) error { return nil }\n\nvar _ = buildcache.LeanProductOf(nil, buildcache.Handed{}, maker{}.build)\n",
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

// handedBuildsIn is each call of buildcache's LeanProductOf under root whose build argument isn't an identifier naming
// a top-level function, with no receiver, declared in the same package, as "<file>:<line>: <why>".
func handedBuildsIn(test *testing.T, root string) []string {
	test.Helper()
	const importPath = "github.com/system-inc/adamic/internal/buildcache"
	type parsed struct {
		name string
		file *ast.File
		set  *token.FileSet
	}
	packages := map[string][]parsed{}
	walkError := filepath.WalkDir(root, func(name string, entry os.DirEntry, pathError error) error {
		if pathError != nil {
			return nil
		}
		if entry.IsDir() &&
			(entry.Name() == ".git" || entry.Name() == "node_modules" || name == filepath.Join(root, "cohere")) {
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

// leanCallersIn is every package under root, by its directory relative to root, a file of which calls buildcache's
// LeanProduct or LeanGet.
func leanCallersIn(test *testing.T, root string) []string {
	test.Helper()
	const importPath = "github.com/system-inc/adamic/internal/buildcache"
	found := map[string]bool{}
	walkError := filepath.WalkDir(root, func(name string, entry os.DirEntry, pathError error) error {
		if pathError != nil {
			return nil
		}
		if entry.IsDir() &&
			(entry.Name() == ".git" || entry.Name() == "node_modules" || name == filepath.Join(root, "cohere")) {
			return filepath.SkipDir
		}
		if entry.IsDir() ||
			!strings.HasSuffix(name, ".go") ||
			filepath.Dir(name) == filepath.Join(root, "internal", "buildcache") {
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
			local = "buildcache"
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

// A windowed lean build of buildcache's own, or of a lean caller naming its census (runtimeproducts, #gr5y0yf item 1),
// is keyed by the code that makes it (leanRecipeFor, #earlycut, Node's approved design), never by the recipe of the
// binary that settled it. A build that isn't lean, a lean build whose window opened late, and the windowed build of a
// lean caller naming no census (agreementproducts) keep the binary's whole recipe: a caller's code is keyed lean only
// once its census holds, failing closed (Node's reading 1). Two lean builds one process settles, buildcache's own and
// runtimeproducts', are each keyed by its own caller's recipe. Mutants that each fail it: a windowed lean build given
// the whole recipe; a late window given the lean recipe; a caller naming no census given the lean recipe; a caller
// naming one given the whole recipe; the lean recipes held by the binary alone, not the caller; Report.Lean set for the
// whole recipe.
// Not parallel: newRig, and it replaces recipeFor and leanRecipeFor.
func TestALeanBuildIsKeyedByTheCodeThatMakesIt(test *testing.T) {
	runtimeCaller, agreementCaller := modulePath+
		"/internal/native/runtimeproducts", modulePath+"/internal/native/agreementproducts"
	// Each recipe by a file of its own: the whole recipe go.mod, buildcache's lean recipe notes.txt, a caller's go.sum.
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
			"a windowed lean build of buildcache's own: taken as %q, entries %q, recipes asked %q; want the lean recipe alone",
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
	// One process settling buildcache's own lean build and runtimeproducts': each its own caller's recipe, asked once.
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
			"one process's two lean builds: buildcache's own %q, runtimeproducts' %q, recipes asked %q; want each its own caller's",
			own,
			archive,
			askedTogether,
		)
	}
}

// A runtime archive's settled key moves with every package runtimeproducts imports, and never with a package of the
// tree outside its import closure (Node's must 1 on #gr5y0yf item 1): its lean recipe is derived from the caller's
// imports as the build settles (leanRecipeOf), never named. In a tree of its own, runtimeproducts imports
// internal/native, which imports internal/ir, and internal/lower sits beside them, imported only by a file of native a
// build tag leaves out: an edit of native or of ir, or a file added to ir, moves the key, and an edit of lower leaves
// it. The closure is listed under the settling binary's own build settings, by the function that lists its whole recipe
// (recipeListed): under -tags=fancy, which compiles the tagged file in, the same edit of lower moves the key. Mutants
// that each fail it: the caller listed without what it links; the caller's lean recipe swapped for buildcache's own;
// the lean listing run without the binary's settings.
// Not parallel: newRig, and it replaces leanRecipeFor.
func TestARuntimeArchivesKeyMovesWithItsImportClosureAlone(test *testing.T) {
	caller := modulePath + "/internal/native/runtimeproducts"
	tree := map[string]string{
		"internal/buildcache/buildcache.go":                  "package buildcache\n",
		"internal/native/runtimeproducts/runtimeproducts.go": "package runtimeproducts\n\nimport _ \"github.com/system-inc/adamic/internal/native\"\n",
		"internal/native/native.go":                          "package native\n\nimport _ \"github.com/system-inc/adamic/internal/ir\"\n",
		"internal/ir/ir.go":                                  "package ir\n",
		"internal/lower/lower.go":                            "package lower\n",
		"internal/native/fancy.go":                           "//go:build fancy\n\npackage native\n\nimport _ \"github.com/system-inc/adamic/internal/lower\"\n",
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
		"an edit of internal/native, which runtimeproducts imports": {
			"internal/native/native.go": tree["internal/native/native.go"] + "\nconst Edited = 1\n",
		},
		"an edit of internal/ir, which internal/native imports": {
			"internal/ir/ir.go": "package ir\n\nconst Edited = 1\n",
		},
		"an empty file added to internal/ir": {"internal/ir/added.go": "package ir\n"},
	} {
		if key := settled(edited); key == base {
			test.Errorf("%s left the archive's key at %s", name, base[:12])
		}
	}
	if key := settled(
		map[string]string{"internal/lower/lower.go": "package lower\n\nconst Edited = 1\n"},
	); key != base {
		test.Errorf(
			"an edit of internal/lower, outside runtimeproducts' import closure, moved the archive's key from %s to %s",
			base[:12],
			key[:12],
		)
	}
	fancy := []string{"-tags=fancy"}
	if tagged, key := settledUnder(fancy, nil), settledUnder(
		fancy,
		map[string]string{"internal/lower/lower.go": "package lower\n\nconst Edited = 1\n"},
	); key == tagged {
		test.Errorf(
			"under -tags=fancy, which compiles native's tagged file and its import of internal/lower in, an edit of lower left the archive's key at %s",
			tagged[:12],
		)
	}
}

// A lean caller opens the lean recipe to its builds only by naming its census (#gr5y0yf item 1, Node's condition 1),
// and every test its census names is one its package's test binary runs on the line: a top-level func Test<Name>(t
// *testing.T) in a _test.go file of that package, one go builds for linux/amd64. An entry naming none fails closed, to
// the whole recipe (leanRecipeTaken), and so does any package that isn't a lean caller. runtimeproducts' census names
// both its tests, its build's reach and its path's reads, since either alone leaves the gate open without the other's
// proof. Mutants that each fail it: an entry naming a census test that doesn't exist, or a renamed one, as
// TestTheArchivesBuildPathReadsOnlyWhatItsKeyHolds renamed in census_test.go; one naming a test in a file built for
// another platform; one naming a function that isn't a test; runtimeproducts' census without its path's test;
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
		func(reviewed leanCaller) bool { return reviewed.packageDirectory == "internal/native/runtimeproducts" },
	)
	for _, want := range []string{
		"TestTheRuntimeBuildReachesOnlyItsDeclaredFiles",
		"TestTheArchivesBuildPathReadsOnlyWhatItsKeyHolds",
	} {
		if runtimeproducts < 0 || !slices.Contains(leanCallers[runtimeproducts].census.tests, want) {
			test.Errorf("runtimeproducts' census doesn't name %s", want)
		}
	}
	countproducts := slices.IndexFunc(
		leanCallers,
		func(reviewed leanCaller) bool { return reviewed.packageDirectory == "internal/oracle/countproducts" },
	)
	for _, want := range []string{
		"TestTheCountBuildReachesOnlyItsDeclaredFiles",
		"TestTheCountProductsPathReadsOnlyWhatItsKeyHolds",
	} {
		if countproducts < 0 || !slices.Contains(leanCallers[countproducts].census.tests, want) {
			test.Errorf("countproducts' census doesn't name %s", want)
		}
	}
	if !leanRecipeTaken("") || leanRecipeTaken(modulePath+"/stage1/cohere/lint") {
		test.Error("buildcache's own build must take the lean recipe, and a package that isn't a lean caller never")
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

// A lean build's recipe is the code that makes it, from the tree (leanRecipeOf): buildcache and every package of the
// tree it links, each by every non-test file, and a lean caller's package with its whole import closure (Node's must 1
// on
// #gr5y0yf item 1). So a runtime archive keys runtimeproducts, internal/toolchain, buildcache's gobuild.go (goProduct's
// closure and withOutsideHeaders, which run a go build) and every package runtimeproducts links,
// internal/native_runtime and ccjobserver among them, and never the compiler, which runtimeproducts no longer links
// (internal/native, ir and flow, #tb722h2 H2), nor the settling binary's own: internal/oracle's and internal/lower's
// files, or a dependency's test files. buildcache's own lean build keys no caller and buildcache whole too, and a
// process naming no package is refused, as recipeOf refuses it. Mutants that each fail it: the caller listed without
// what it links; buildcache keyed by its make files alone; the caller left out; the refusal dropped.
func TestALeanRecipeIsTheCodeThatMakesTheBuild(test *testing.T) {
	test.Parallel()
	root := repositoryRootForTest(test)
	caller := modulePath + "/internal/native/runtimeproducts"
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
		"content internal/buildcache/make_go.go",
		"content internal/buildcache/gobuild.go",
		"content internal/buildcache/settle.go",
		"content internal/toolchain/",
		"content internal/native/runtimeproducts/runtimeproducts.go",
		"package listing internal/native/runtimeproducts",
		"content go.mod",
		"content internal/native_runtime/library.go",
		"content internal/ccjobserver/",
	} {
		if !has(lean, want) {
			test.Errorf("a runtime archive's lean recipe lacks %q: %q", want, lean)
		}
	}
	for _, unwanted := range []string{
		"content internal/oracle/",
		"content internal/lower/",
		"content internal/native/runtimeproducts/census_test.go",
		"content internal/native_runtime/library_test.go",
		"content internal/buildcache/precise_test.go",
		"content internal/native/emit_expressions.go",
		"content internal/ir/",
		"content internal/flow/",
		"package listing internal/ir",
	} {
		if has(lean, unwanted) {
			test.Errorf("a runtime archive's lean recipe holds %q", unwanted)
		}
	}
	if has(own, "content internal/native/runtimeproducts/") || !has(own, "content internal/buildcache/gobuild.go") {
		test.Errorf("buildcache's own lean recipe: %q", own)
	}
	if !has(whole, "content internal/native/emit_expressions.go") {
		test.Errorf("the settling binary's whole recipe lacks the compiler: %q", whole)
	}
}

// A lean build is buildcache's own when buildcache asks for it, a reviewed caller's when one of leanCallers does, and
// no lean build when any other package does: its code is unreviewed, so it keeps the whole recipe. The caller is read
// from the runtime's spelling of a function. Mutant: an unreviewed caller's build made lean.
func TestALeanBuildIsBuildcachesOrAReviewedCallers(test *testing.T) {
	test.Parallel()
	for symbol, want := range map[string]string{
		"github.com/system-inc/adamic/internal/native/runtimeproducts.Build.func1": modulePath +
			"/internal/native/runtimeproducts",
		"github.com/system-inc/adamic/internal/buildcache.goProduct":          buildcachePackage,
		"github.com/system-inc/adamic/internal/buildcache.(*goRequest).build": buildcachePackage,
		"main.main": "main",
	} {
		if got := functionPackage(symbol); got != want {
			test.Errorf("%s is %q's, want %q", symbol, got, want)
		}
	}
	if lean := leanBuildOf(buildcachePackage); lean == nil || lean.caller != "" {
		test.Errorf("buildcache's own build: %+v", lean)
	}
	if lean := leanBuildOf(
		modulePath + "/internal/native/runtimeproducts",
	); lean == nil || lean.caller != modulePath+"/internal/native/runtimeproducts" {
		test.Errorf("a reviewed caller's build: %+v", lean)
	}
	if lean := leanBuildOf(modulePath + "/stage1/cohere/lint"); lean != nil {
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

// Under ADAMIC_BUILD_LEAN=off, Loom's switch while a lean mismatch is open, no build is lean: buildcache's own and a
// reviewed caller's alike take the whole recipe. Mutant: the switch unread.
// Not parallel: test.Setenv.
func TestNoBuildIsLeanWhileLoomTurnsLeanOff(test *testing.T) {
	for _, caller := range []string{buildcachePackage, modulePath + "/internal/native/runtimeproducts"} {
		if leanBuildOf(caller) == nil {
			test.Fatalf("%s's build isn't lean with lean on", caller)
		}
	}
	test.Setenv("ADAMIC_BUILD_LEAN", "off")
	for _, caller := range []string{buildcachePackage, modulePath + "/internal/native/runtimeproducts"} {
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

// A read through a symbolic link and then `..` is keyed where the kernel lands, the link's target's parent, never where
// filepath.Clean puts it by the spelling: chg_6p4j4p8f's node_fs_directory_inputs, whose oracles read link-deep/..,
// with link-deep a link to nested/deeper, so an entry read there, link-deep/../link-inside, is nested/link-inside, a
// link the tree carries, where the spelling's link-inside beside link-deep is no path at all, and was refused as
// untracked (Adam, Oct 18). The link a `..` stepped out of is keyed too, since it decides where the read lands, even
// where it lands where the spelling does (link-directory/..), which keeps the spelling; a dangling link's `..` stops at
// the link, as the kernel's lookup does. Mutants that each fail it: kernelPath back to filepath.Clean, which refuses
// the run; the crossed links unrecorded; a link crossed only when it lands elsewhere; a dangling link's `..` taken by
// its spelling.
// Not parallel: newRig.
func TestAReadThroughALinkThenDotDotIsKeyedWhereTheKernelLands(test *testing.T) {
	rig := newRig(test)
	inputs := filepath.Join(rig.root, "inputs")
	write(test, inputs, "nested/inside.txt", "inside\n")
	write(test, inputs, "nested/deeper/leaf.txt", "leaf\n")
	write(test, inputs, "plain.txt", "plain\n")
	for link, target := range map[string]string{
		"nested/link-inside": "inside.txt",
		"link-deep":          "nested/deeper",
		"link-directory":     "nested",
		"dangling":           "absent",
	} {
		if symlinkError := os.Symlink(target, filepath.Join(inputs, link)); symlinkError != nil {
			test.Fatal(symlinkError)
		}
	}
	gitIn(test, rig.root, "add", "inputs")
	gitIn(test, rig.root, "commit", "-q", "-m", "inputs")
	forgetTracked()
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	child := rig.pid + 1
	// Spelled by hand: r.path joins, and filepath.Join cleans the `..` away before the trace holds it.
	rig.window(build.Build, func() {
		rig.add(
			rig.pid,
			`newfstatat(AT_FDCWD, %q, {st_mode=S_IFLNK|0777, st_size=10, ...}, AT_SYMLINK_NOFOLLOW) = 0`,
			rig.root+"/inputs/link-deep/../link-inside",
		)
		rig.add(rig.pid, `clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD) = %d`, child)
		rig.add(child, `chdir(%q) = 0`, rig.path("inputs"))
		rig.add(
			child,
			`newfstatat(AT_FDCWD, "link-deep/../deeper/leaf.txt", {st_mode=S_IFREG|0644, st_size=5, ...}, 0) = 0`,
		)
		rig.add(
			child,
			`newfstatat(AT_FDCWD, "link-directory/../link-deep", {st_mode=S_IFLNK|0777, st_size=13, ...}, AT_SYMLINK_NOFOLLOW) = 0`,
		)
		rig.add(
			child,
			`newfstatat(AT_FDCWD, "dangling/../plain.txt", 0x7ffc, 0) = -1 ENOENT (No such file or directory)`,
		)
		rig.add(child, "+++ exited with 0 +++")
	})
	settlement := rig.settle(test)
	if len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	got := rig.entries(test, build.NameKey)
	for _, want := range []string{
		"link inputs/link-deep",
		"link inputs/nested/link-inside",
		"exists inputs/nested/deeper/leaf.txt",
		"link inputs/link-directory",
		"link inputs/dangling",
	} {
		if !slices.Contains(got, want) {
			test.Fatalf("the read set %q lacks %q", got, want)
		}
	}
	for _, spelled := range []string{
		"inputs/link-inside",
		"inputs/deeper/leaf.txt",
		"inputs/deeper",
		"inputs/plain.txt",
	} {
		if slices.ContainsFunc(got, func(entry string) bool { return strings.HasSuffix(entry, " "+spelled) }) {
			test.Fatalf("the read set %q keys the spelling's %s", got, spelled)
		}
	}
}

// handedBuilding is a LeanProductOf build, a top-level function of what it's handed: it writes port's product.
func handedBuilding(_ Handed, directory string) error {
	return building("built")(directory)
}

// A LeanProductOf build is keyed by its window and its declared files, as a lean build is, and its handed paths never
// key it by their spelling (#zb9268t, Node's and Tests' rulings). Settle already refuses reading what a handed path
// holds outside the tree's and the cache's places ("other"), and what's under the temporary directory that the run
// didn't make; what it keys by spelling is a path only looked for, an absolute entry. So a handed build that looks for
// a path at or under a handed root refuses the settle, named; one reading only the tree settles; and a lean build that
// isn't handed keeps today's absolute entry for the same lookup. A lookup under home, kept as a home entry by its ~/
// spelling, refuses as an absolute one does. Mutants that each fail it: the refusal off; the handed paths never
// journaled; a root matched by prefix without its separator; Settle handing the refusal no home.
// Not parallel: newRig.
func TestAHandedBuildsAbsoluteReadUnderItsPathsRefusesIt(test *testing.T) {
	outside := "/var/lib/adamic-handed-zb9268t"
	home, homeDirectoryError := os.UserHomeDir()
	if homeDirectoryError != nil {
		test.Fatal(homeDirectoryError)
	}
	inHome := filepath.Join(home, "adamic-handed-zb9268t")
	for _, each := range []struct {
		name, root, path string
		read             func(rig *rig, pid int, path string)
		handed           bool
		refused          string
	}{
		{"looked for under a handed path", outside, outside + "/specs.json", (*rig).missing, true, "by its spelling"},
		{
			"looked for beside a handed path, not under it",
			outside,
			outside + "-sibling/specs.json",
			(*rig).missing,
			true,
			"",
		},
		{"content under a handed path", outside, outside + "/specs.json", (*rig).open, true, "other"},
		{
			"content under the temporary directory",
			outside,
			filepath.Join(os.TempDir(), "adamic-handed-zb9268t", "specs.json"),
			(*rig).open,
			true,
			"temp not made by this run",
		},
		{"the tree alone", outside, "source/a.c", (*rig).open, true, ""},
		{"looked for by a lean build that isn't handed", outside, outside + "/specs.json", (*rig).missing, false, ""},
		{
			"looked for under a handed path in home",
			inHome,
			inHome + "/node_modules/missing.js",
			(*rig).missing,
			true,
			"by its spelling",
		},
	} {
		// Not parallel: newRig changes the working directory (test.Chdir), repositoryRoot and the
		// build environment (ADAMIC_BUILD_TRACE, ADAMIC_BUILD_CACHE_DIR) through test.Setenv.
		test.Run(each.name, func(test *testing.T) {
			rig := newRig(test)
			if each.handed {
				LeanProductOf(test, Handed{Inputs: port, Paths: []string{each.root}}, handedBuilding)
			} else {
				LeanProduct(test, port, building("built"))
			}
			build := rig.built(test)["port"]
			rig.window(build.Build, func() { each.read(rig, rig.pid, each.path) })
			settlement := rig.settle(test)
			refusals := strings.Join(settlement.Refused, "\n")
			switch {
			case each.refused != "" && (len(settlement.Refused) != 1 || !strings.Contains(refusals, each.refused)):
				test.Fatalf(
					"settled %q, refused %q; want refused for %q",
					settlement.Settled,
					settlement.Refused,
					each.refused,
				)
			case each.refused == "" && len(settlement.Settled) != 1:
				test.Fatalf("settled %q, refused %q; want it settled", settlement.Settled, settlement.Refused)
			}
		})
	}
}

// A path is classed by the deepest of home and the temporary places that holds it, whichever way they nest (#e1wpvc7,
// Loom's ruling): a sealed image's home is /tmp/home, under a temporary place, and a keeper box's job tmpdir is
// ~/.cache/loom-keeper-tmp, a temporary place under home. With home under the test's temporary directory, a content
// read in home refuses naming home, a handed build's lookup under a handed path in home refuses by its spelling, and a
// lean build's lookup in home is kept as a home entry. With `TMPDIR` under home, a content read in it refuses as temp
// the run didn't make, a lean build's lookup in it keeps no home entry, and a content read beside it in home refuses
// naming home. Mutants that each fail it: the temporary places matched first, first match wins (home under a temporary
// place); home matched first (the temporary place under home).
// Not parallel: newRig, and it sets `HOME` and `TMPDIR`.
func TestAPathIsClassedByTheDeepestOfHomeAndTheTemporaryPlaces(test *testing.T) {
	keeper := filepath.Join(".cache", "loom-keeper-tmp")
	// port built whole, lean, and lean handed a path in home.
	whole := func(test *testing.T, _ string) { Product(test, port, building("built")) }
	lean := func(test *testing.T, _ string) { LeanProduct(test, port, building("built")) }
	handed := func(test *testing.T, home string) {
		LeanProductOf(
			test,
			Handed{Inputs: port, Paths: []string{filepath.Join(home, "adamic-handed-e1wpvc7")}},
			handedBuilding,
		)
	}
	for _, each := range []struct {
		name string
		// temporary is `TMPDIR`, relative to home, or "" to leave `TMPDIR` as the run has it; path is the read,
		// relative to home too.
		temporary, path string
		build           func(test *testing.T, home string)
		read            func(rig *rig, pid int, path string)
		// refused is what the refusal names, followed by the read's path when it ends in ": " as a class's list does,
		// or "" for a settled build, whose set holds entry when kept and doesn't when not.
		refused, entry string
		kept           bool
	}{
		{
			"home under a temporary place, its content read",
			"",
			".adamic-not-keyable",
			whole,
			(*rig).open,
			"home: ",
			"",
			false,
		},
		{
			"home under a temporary place, a handed build's lookup",
			"",
			"adamic-handed-e1wpvc7/node_modules/missing.js",
			handed,
			(*rig).missing,
			"by its spelling",
			"",
			false,
		},
		{
			"home under a temporary place, a lean build's lookup",
			"",
			"adamic-e1wpvc7/missing.js",
			lean,
			(*rig).missing,
			"",
			"home ~/adamic-e1wpvc7/missing.js",
			true,
		},
		{
			"a temporary place under home, its content read",
			keeper,
			filepath.Join(keeper, "adamic-left-by-someone"),
			whole,
			(*rig).open,
			"temp not made by this run: ",
			"",
			false,
		},
		{
			"a temporary place under home, a lean build's lookup",
			keeper,
			filepath.Join(keeper, "adamic-e1wpvc7", "missing.js"),
			lean,
			(*rig).missing,
			"",
			"home ~/" + filepath.ToSlash(filepath.Join(keeper, "adamic-e1wpvc7", "missing.js")),
			false,
		},
		{
			"a temporary place under home, a content read beside it",
			keeper,
			filepath.Join(".cache", "adamic-not-keyable"),
			whole,
			(*rig).open,
			"home: ",
			"",
			false,
		},
	} {
		// Not parallel: newRig changes the working directory (test.Chdir) and repositoryRoot, and the
		// subtest sets `HOME` and `TMPDIR` through test.Setenv for the settle.
		test.Run(each.name, func(test *testing.T) {
			rig := newRig(test)
			// Resolved, as the rig's root is: a read recorded through a link is classed as what it resolves to.
			directory, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
			if resolveSymlinksError != nil {
				test.Fatal(resolveSymlinksError)
			}
			home := filepath.Join(directory, "home")
			if createDirectoryError := os.MkdirAll(filepath.Join(home, keeper), 0o755); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
			each.build(test, home)
			build := rig.built(test)["port"]
			path := filepath.Join(home, each.path)
			rig.window(build.Build, func() { each.read(rig, rig.pid, path) })
			// Only the settle reads them: the build ran under the run's own home and temporary directory.
			test.Setenv("HOME", home)
			if each.temporary != "" {
				test.Setenv("TMPDIR", filepath.Join(home, each.temporary))
			}
			settlement := rig.settle(test)
			if each.refused != "" {
				want := each.refused
				if strings.HasSuffix(want, ": ") {
					want += path
				}
				if len(settlement.Refused) != 1 ||
					!strings.Contains(settlement.Refused[0], want) ||
					len(settlement.Settled) != 0 {
					test.Fatalf(
						"settled %q, refused %q; want a refusal naming %q",
						settlement.Settled,
						settlement.Refused,
						want,
					)
				}
				return
			}
			if len(settlement.Settled) != 1 {
				test.Fatalf("settled %q, refused %q; want it settled", settlement.Settled, settlement.Refused)
			}
			if entries := rig.entries(test, build.NameKey); slices.Contains(entries, each.entry) != each.kept {
				test.Fatalf("the read set %q holding %q is %v; want %v", entries, each.entry, !each.kept, each.kept)
			}
		})
	}
}

// A LeanProductOf build's read of a file of the tree its Files don't name is keyed by its window (Tests' condition on
// stage3/lane/adaptedtree): a lean caller's census holds what its Go code reaches, and no census sees what a process it
// starts reads, as the adapted tree's python reads the adaptations beside apply.py. So a handed build whose child reads
// an undeclared file settles with that file's content in its set, a runner finds the product, and an edit to the file
// misses, naming it. Outside a trace every product, lean or not, is keyed by its declared inputs alone, for its own
// machine, and never leaves it: the tree builder refuses an untraced build, and a runner never builds. Mutants that
// each fail it: a lean build's reads taken without its window; the window's subprocesses dropped.
// Not parallel: newRig.
func TestAHandedBuildsUndeclaredReadIsKeyedByItsWindow(test *testing.T) {
	rig := newRig(test)
	LeanProductOf(test, Handed{Inputs: port, Paths: []string{"/var/lib/adamic-handed-undeclared"}}, handedBuilding)
	build := rig.built(test)["port"]
	child := rig.pid + 1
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
	if slices.Contains(port.Files, "notes.txt") {
		test.Fatalf("port declares notes.txt, so its read proves nothing undeclared: %q", port.Files)
	}
	if entries := rig.entries(test, build.NameKey); !slices.Contains(entries, "content notes.txt") {
		test.Fatalf("the set of a handed build whose child read notes.txt lacks it: %q", entries)
	}
	product, readingError := reading(test, port)
	if readingError != nil {
		test.Fatalf("a runner didn't find the settled product: %v", readingError)
	}
	write(test, rig.root, "notes.txt", "another note\n")
	if found, readingError := reading(
		test,
		port,
	); !errors.Is(readingError, ErrNotBuilt) || !strings.Contains(readingError.Error(), "content notes.txt") {
		test.Fatalf(
			"an edit to the undeclared file it read found %q, %v; want a miss naming content notes.txt (it was %s)",
			found,
			readingError,
			product,
		)
	}
}

// refusedHandedRead holds a handed build's reads by where they sit, as spelled and as resolved, whatever kind keys them
// by their spelling (Tests' musts on c4e510e52d): a root handed through a link against the path the window recorded
// resolved, and the other way round; a temporary directory reached through a link; a lookup under home, which the
// window keeps as a home entry by its ~/ spelling (Builder's npm installs sit at ~/loom-builder/node/<hash>); and a
// system directory, keyed by whether it's there. A product and a system file are valued by content, and a tree entry is
// the tree's, so those are kept. Mutants that each fail it: roots and reads compared only as spelled; a home entry left
// unexpanded; only absolute entries checked.
func TestAHandedBuildRefusesAReadKeyedBySpellingUnderItsPathsHoweverItsSpelled(test *testing.T) {
	test.Parallel()
	real, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	link := filepath.Join(test.TempDir(), "link")
	if symlinkError := os.Symlink(real, link); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	home := "/home/adamic-handed-zb9268t"
	install := home + "/loom-builder/node/abc"
	elsewhere := "/var/lib/adamic-handed-zb9268t-temporary"
	for _, each := range []struct {
		name      string
		handed    []string
		temporary string
		read      readEntry
		refused   bool
	}{
		{
			"a root handed through a link, the read recorded resolved",
			[]string{filepath.Join(link, "handed")},
			elsewhere,
			readEntry{Kind: "absolute", Path: filepath.Join(real, "handed", "specs.json")},
			true,
		},
		{
			"a root handed resolved, the read recorded through a link",
			[]string{filepath.Join(real, "handed")},
			elsewhere,
			readEntry{Kind: "absolute", Path: filepath.Join(link, "handed", "specs.json")},
			true,
		},
		{
			"a temporary directory reached through a link",
			nil,
			link,
			readEntry{Kind: "absolute", Path: filepath.Join(real, "specs.json")},
			true,
		},
		{
			"beside a root handed through a link",
			[]string{filepath.Join(link, "handed")},
			elsewhere,
			readEntry{Kind: "absolute", Path: filepath.Join(real, "handed-sibling", "specs.json")},
			false,
		},
		{
			"a lookup under home kept by its spelling",
			[]string{install},
			elsewhere,
			readEntry{Kind: "home", Path: "~/loom-builder/node/abc/node_modules/missing.js"},
			true,
		},
		{
			"a lookup under home beside the root",
			[]string{install},
			elsewhere,
			readEntry{Kind: "home", Path: "~/loom-builder/node/abcd/node_modules/missing.js"},
			false,
		},
		{
			"a system directory under a root",
			[]string{"/usr/lib/adamic-handed-zb9268t"},
			elsewhere,
			readEntry{Kind: "system directory", Path: "/usr/lib/adamic-handed-zb9268t/x"},
			true,
		},
		{
			"a system file under a root",
			[]string{"/usr/lib/adamic-handed-zb9268t"},
			elsewhere,
			readEntry{Kind: "system", Path: "/usr/lib/adamic-handed-zb9268t/x"},
			false,
		},
		{
			"a product under a root",
			[]string{"/var/cache/adamic-handed-zb9268t"},
			elsewhere,
			readEntry{Kind: "product", Path: "/var/cache/adamic-handed-zb9268t/0123456789ab"},
			false,
		},
		{
			"a tree entry spelled like a root",
			[]string{"source"},
			elsewhere,
			readEntry{Kind: "exists", Path: "source/a.c"},
			false,
		},
	} {
		test.Run(each.name, func(test *testing.T) {
			// Each row only reads the roots the parent made, so the rows run side by side.
			test.Parallel()
			entry := journalEntry{Handed: handedRoots(each.handed), Temporary: each.temporary}
			why := refusedHandedRead(entry, readSet{Entries: []readEntry{each.read}}, home)
			if refused := why != ""; refused != each.refused {
				test.Fatalf(
					"refusedHandedRead(%q under %q) = %q; want refused %v",
					each.read.Path,
					each.handed,
					why,
					each.refused,
				)
			}
		})
	}
}

// An upstream settled again in one tree with other bytes still values as its reader recorded (#xjqwsad, block 165's
// lint void): the set the reader found it by is pinned for the tree, so the union never folds it away, and a product
// entry is valued by the set, valid on this tree with its product here, whose product has the bytes the entry
// recorded, the newest only when none does. D reads U at its first build; U settles five times more, each with other
// bytes; D is still found, with U's first build as its upstream, in this cache and in a copy of it at another path, a
// runner's. Mutants that each fail it: the pin off; the match off.
// Not parallel: newRig, and it sets ADAMIC_BUILD_TRACE.
func TestAReaderStillFindsTheUpstreamBuildItRead(test *testing.T) {
	rig := newRig(test)
	built, reader := strings.Repeat("a", 64), strings.Repeat("d", 64)
	settle := func(nameKey string, entries []readEntry, content string) string {
		test.Helper()
		_, evaluated, _, recordUnionError := recordUnion(rig.root, rig.cache, nameKey, nameKey[:1], readSet{
			Entries: entries,
		}, func(key string) string {
			directory := filepath.Join(rig.cache, key)
			write(test, directory, "out", content)
			return directory
		})
		if recordUnionError != nil {
			test.Fatal(recordUnionError)
		}
		return evaluated.key
	}
	first := settle(built, []readEntry{{Kind: "content", Path: "source/a.c"}}, "first")
	read := settle(reader, []readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: built}}, "reader")
	for index, path := range []string{"source/b.c", "include/x.h", "notes.txt", "go.sum", "go.mod"} {
		settle(
			built,
			[]readEntry{{Kind: "content", Path: "source/a.c"}, {Kind: "content", Path: path}},
			fmt.Sprintf("build %d", index),
		)
	}
	// A lookup outside the trace, as a runner's or the next build's, holding nothing from the settlements.
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	readProducts.Clear()
	elsewhere := filepath.Join(test.TempDir(), "cache")
	if copyFileSystemError := os.CopyFS(elsewhere, os.DirFS(rig.cache)); copyFileSystemError != nil {
		test.Fatal(copyFileSystemError)
	}
	for _, cache := range []string{rig.cache, elsewhere} {
		found, productForError := productFor(rig.root, cache, reader, 0, nil)
		if productForError != nil || found.key != read {
			test.Fatalf(
				"in %s the reader is found under %q (%v, %s), want %s",
				cache,
				found.key,
				productForError,
				found.why,
				read,
			)
		}
		if !slices.ContainsFunc(
			found.upstreams,
			func(one upstream) bool { return one.directory == filepath.Join(cache, first) },
		) {
			test.Fatalf("in %s the reader's upstreams are %+v, want U's first build %s", cache, found.upstreams, first)
		}
	}
}

// Adam's shape (#xjqwsad, chg_08hty4at's tree on Adam, three times): within one tree's build, re-records of an upstream
// (rerecord's recordReads, a set that found its product under a key it didn't store) put each set first, so the cap's
// trim pushes out the oldest, and a re-record of the same entries replaces it outright: either way the very set a
// reader in the tree names leaves its file, and no seed check can catch that. The pin keeps it through both. D reads
// U's first build; U is re-recorded keptSets+1 times with other entries and once with the first's own entries under
// another key, then settled once more with other bytes, its product here; U's file still holds the first set, and D is
// still found with U's first build as its upstream, by the bytes it recorded, not the newest's. Mutants that each fail
// it: the trim ignoring pins (keptSetsOf evicting at the cap); recordReads replacing a pinned set of the same entries;
// entryProduct taking the newest always (Node's).
// Not parallel: newRig, and it sets ADAMIC_BUILD_TRACE.
func TestAReRecordInTheTreeKeepsTheSetAReaderNames(test *testing.T) {
	rig := newRig(test)
	built, reader := strings.Repeat("a", 64), strings.Repeat("d", 64)
	settle := func(nameKey string, entries []readEntry, content string) string {
		test.Helper()
		_, evaluated, _, recordUnionError := recordUnion(rig.root, rig.cache, nameKey, nameKey[:1], readSet{
			Entries: entries,
		}, func(key string) string {
			directory := filepath.Join(rig.cache, key)
			write(test, directory, "out", content)
			return directory
		})
		if recordUnionError != nil {
			test.Fatal(recordUnionError)
		}
		return evaluated.key
	}
	firstEntries := []readEntry{{Kind: "content", Path: "source/a.c"}}
	first := settle(built, firstEntries, "first")
	read := settle(reader, []readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: built}}, "reader")
	rerecords := [][]readEntry{}
	for _, path := range []string{"source/b.c", "include/x.h", "notes.txt", "go.sum", "go.mod"} {
		rerecords = append(rerecords, []readEntry{{Kind: "content", Path: "source/a.c"}, {Kind: "content", Path: path}})
	}
	rerecords = append(rerecords, []readEntry{{Kind: "content", Path: "source/a.c", Value: "another build's"}})
	for index, entries := range rerecords {
		if recordReadsError := recordReads(
			rig.cache,
			built,
			"a",
			readSet{Recorded: now(), Key: fmt.Sprintf("%064x", index+1), Entries: entries},
		); recordReadsError != nil {
			test.Fatal(recordReadsError)
		}
	}
	// And U settles once more in the tree with other bytes, its product here, so the newest set with a product present
	// is that later build's: only the match finds the first.
	if later := settle(
		built,
		[]readEntry{{Kind: "content", Path: "source/a.c"}, {Kind: "content", Path: "include/x.h"}},
		"later",
	); later == first {
		test.Fatalf("U's later build kept the first's key %s", first)
	}
	file, loadReadsError := loadReads(rig.cache, built)
	if loadReadsError != nil {
		test.Fatal(loadReadsError)
	}
	if len(rerecords)-1 <= keptSets ||
		!slices.ContainsFunc(file.Sets, func(set readSet) bool { return set.Key == first }) {
		test.Fatalf(
			"U's read set file holds %d sets without U's first build %s, after %d re-records",
			len(file.Sets),
			first,
			len(rerecords),
		)
	}
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	readProducts.Clear()
	found, productForError := productFor(rig.root, rig.cache, reader, 0, nil)
	if productForError != nil || found.key != read {
		test.Fatalf("the reader is found under %q (%v, %s), want %s", found.key, productForError, found.why, read)
	}
	if !slices.ContainsFunc(
		found.upstreams,
		func(one upstream) bool { return one.directory == filepath.Join(rig.cache, first) },
	) {
		test.Fatalf("the reader's upstreams are %+v, want U's first build %s", found.upstreams, first)
	}
}

// A reader is never valued through a set the lookup itself refuses (refusedSet, #xjqwsad): U's first build is keyed by
// the lean recipe and D reads it; U settles once more, whole, with other bytes. With lean keys on, the match finds D by
// U's first build. With them off, no lean key is matched, built or found, so D misses rather than being valued through
// the lean set. Mutant that fails it: entryProduct not asking refusedSet. A ring's set, refusedSet's other case, is
// held through lookupProduct by the ring tests.
// Not parallel: newRig, and it sets ADAMIC_BUILD_TRACE and ADAMIC_BUILD_LEAN.
func TestAReaderIsNeverValuedThroughASetTheLookupRefuses(test *testing.T) {
	rig := newRig(test)
	built, reader := strings.Repeat("a", 64), strings.Repeat("d", 64)
	settle := func(nameKey string, set readSet, content string) string {
		test.Helper()
		_, evaluated, _, recordUnionError := recordUnion(rig.root, rig.cache, nameKey, nameKey[:1], set, func(
			key string,
		) string {
			directory := filepath.Join(rig.cache, key)
			write(test, directory, "out", content)
			return directory
		})
		if recordUnionError != nil {
			test.Fatal(recordUnionError)
		}
		return evaluated.key
	}
	first := settle(built, readSet{Entries: []readEntry{{Kind: "content", Path: "source/a.c"}}, Lean: true}, "first")
	read := settle(
		reader,
		readSet{Entries: []readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: built}}},
		"reader",
	)
	if later := settle(
		built,
		readSet{Entries: []readEntry{{Kind: "content", Path: "source/a.c"}, {Kind: "content", Path: "include/x.h"}}},
		"later",
	); later == first {
		test.Fatalf("U's later build kept the first's key %s", first)
	}
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	readProducts.Clear()
	if found, productForError := productFor(
		rig.root,
		rig.cache,
		reader,
		0,
		nil,
	); productForError != nil || found.key != read {
		test.Fatalf(
			"with lean keys on the reader is found under %q (%v, %s), want %s by U's first build",
			found.key,
			productForError,
			found.why,
			read,
		)
	}
	test.Setenv("ADAMIC_BUILD_LEAN", "off")
	readProducts.Clear()
	if found, productForError := productFor(
		rig.root,
		rig.cache,
		reader,
		0,
		nil,
	); productForError != nil || found.key == read {
		test.Fatalf(
			"with lean keys off the reader is found under %q (%v), valued through U's lean set %s",
			found.key,
			productForError,
			first,
		)
	}
}

// An older set is taken at the key it evaluates to on this tree, never at the one it stored (#xjqwsad, Node's must on
// 82d6702c): U's first build reads source/a.c and D reads it; U settles once more, reading include/x.h alone, with
// other bytes. Then a.c changes. U's newest set still finds the later build, whose bytes aren't D's, and U's first set
// now evaluates to a key with no product under it, so D misses: its upstream changed. Taken at its stored key, the
// first set would hand D its old bytes. Mutant that fails it: entryProduct taking the set at set.Key.
// Not parallel: newRig, and it sets ADAMIC_BUILD_TRACE.
func TestAnOlderSetIsTakenAtTheKeyItEvaluatesToHere(test *testing.T) {
	rig := newRig(test)
	built, reader := strings.Repeat("a", 64), strings.Repeat("d", 64)
	settle := func(nameKey string, entries []readEntry, content string) string {
		test.Helper()
		_, evaluated, _, recordUnionError := recordUnion(rig.root, rig.cache, nameKey, nameKey[:1], readSet{
			Entries: entries,
		}, func(key string) string {
			directory := filepath.Join(rig.cache, key)
			write(test, directory, "out", content)
			return directory
		})
		if recordUnionError != nil {
			test.Fatal(recordUnionError)
		}
		return evaluated.key
	}
	first := settle(built, []readEntry{{Kind: "content", Path: "source/a.c"}}, "first")
	read := settle(reader, []readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: built}}, "reader")
	later := settle(built, []readEntry{{Kind: "content", Path: "include/x.h"}}, "later")
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	forgetHeldForLife()
	if found, productForError := productFor(
		rig.root,
		rig.cache,
		reader,
		0,
		nil,
	); productForError != nil || found.key != read {
		test.Fatalf(
			"before a.c changes the reader is found under %q (%v, %s), want %s by U's first build",
			found.key,
			productForError,
			found.why,
			read,
		)
	}
	write(test, rig.root, "source/a.c", "int a = 2;\n")
	gitIn(test, rig.root, "commit", "-q", "-am", "a.c changes")
	forgetTracked()
	forgetHeldForLife()
	if found, productForError := productFor(
		rig.root,
		rig.cache,
		built,
		0,
		nil,
	); productForError != nil || found.key != later {
		test.Fatalf(
			"after a.c changes U is found under %q (%v, %s), want its later build %s",
			found.key,
			productForError,
			found.why,
			later,
		)
	}
	if found, productForError := productFor(
		rig.root,
		rig.cache,
		reader,
		0,
		nil,
	); productForError != nil || found.key == read {
		test.Fatalf(
			"after a.c changes the reader is found under %q (%v), valued by U's first build %s at its stored key",
			found.key,
			productForError,
			first,
		)
	}
}

// pinnedChain settles a chain of products in `rig`'s cache, a cold tree's shape (fafa8955, #xjqwsad): each of depth+1
// levels L0..Ld settles first reading the level below it, at that one's first build, then a top reader T reads Ld's
// first build, and then every level settles once more, reading include/x.h alone, with other bytes. So every older set
// is pinned and every product entry above L0 takes the fallback. It returns T's name key and the key T is found under.
func pinnedChain(test *testing.T, rig *rig, depth int) (string, string) {
	test.Helper()
	settle := func(nameKey string, entries []readEntry, content string) string {
		test.Helper()
		_, evaluated, _, recordUnionError := recordUnion(rig.root, rig.cache, nameKey, nameKey[:1], readSet{
			Entries: entries,
		}, func(key string) string {
			directory := filepath.Join(rig.cache, key)
			write(test, directory, "out", content)
			return directory
		})
		if recordUnionError != nil {
			test.Fatal(recordUnionError)
		}
		return evaluated.key
	}
	level := func(index int) string { return fmt.Sprintf("%064x", index+1) }
	for index := 0; index <= depth; index++ {
		entries := []readEntry{{Kind: "content", Path: "source/a.c"}}
		if index > 0 {
			entries = append(entries, readEntry{Kind: "product", Path: level(index - 1)})
		}
		settle(level(index), entries, fmt.Sprintf("first %d", index))
	}
	top := strings.Repeat("e", 64)
	read := settle(top, []readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: level(depth)}}, "top")
	for index := 0; index <= depth; index++ {
		settle(level(index), []readEntry{{Kind: "content", Path: "include/x.h"}}, fmt.Sprintf("later %d", index))
	}
	return top, read
}

// A pass walks each upstream's sets once, however many readers ask (#xjqwsad, Node's must on fafa8955): tree fafa8955's
// settle held the cache's graph lock for minutes with 36 settlers behind it, since each level of a chain of pinned
// upstreams was walked twice, once by evaluate and again by setUpstreams, so 2^depth set evaluations. Here a chain ten
// deep is found under its own key by a lookup evaluating at most two sets a level. Mutant that fails it: entryProduct
// not holding its answer in the pass (the memo bypassed).
// Not parallel: newRig, and it sets ADAMIC_BUILD_TRACE.
func TestAPassWalksEachUpstreamsSetsOnce(test *testing.T) {
	rig := newRig(test)
	const depth = 10
	top, read := pinnedChain(test, rig, depth)
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	forgetHeldForLife()
	evaluatedBefore, walkedBefore := fallbackEvaluations.Load(), fallbacksWalked.Load()
	found, productForError := productFor(rig.root, rig.cache, top, 0, nil)
	if productForError != nil || found.key != read {
		test.Fatalf(
			"the top reader is found under %q (%v, %s), want %s by every level's first build",
			found.key,
			productForError,
			found.why,
			read,
		)
	}
	if walked := fallbacksWalked.Load() - walkedBefore; walked > depth+1 {
		test.Fatalf("one lookup made %d fallback walks over %d levels, want at most one a level", walked, depth+1)
	}
	if evaluated := fallbackEvaluations.Load() - evaluatedBefore; evaluated > 2*(depth+1) {
		test.Fatalf(
			"one lookup's fallbacks evaluated %d sets over %d levels, want at most %d, two a level",
			evaluated,
			depth+1,
			2*(depth+1),
		)
	}
}

// A pass's fallbacks evaluate at most fallbackBound sets, then every further one takes its upstream's newest, a miss
// and never another value (#xjqwsad, Node's ruling on fafa8955). Mutant that fails it: the bound never spent.
// Not parallel: newRig, it sets ADAMIC_BUILD_TRACE, and it lowers fallbackBound.
func TestAPassesFallbacksStopAtTheirBound(test *testing.T) {
	rig := newRig(test)
	top, read := pinnedChain(test, rig, 3)
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	original := fallbackBound
	fallbackBound = 2
	test.Cleanup(func() { fallbackBound = original })
	forgetHeldForLife()
	before := fallbackEvaluations.Load()
	found, productForError := productFor(rig.root, rig.cache, top, 0, nil)
	if productForError != nil || found.key == read {
		test.Fatalf(
			"with the bound spent the top reader is found under %q (%v), valued past the bound",
			found.key,
			productForError,
		)
	}
	if evaluated := fallbackEvaluations.Load() - before; evaluated > int64(fallbackBound) {
		test.Fatalf("one lookup's fallbacks evaluated %d sets, past their bound of %d", evaluated, fallbackBound)
	}
}

// Pins are capped (keptPinned): a cache that lives past one tree under one path, adamic's own default one on a
// developer's machine, keeps the newest keptPinned pinned sets past keptSets, never every pin a reader ever made. The
// oldest ones go first, and their readers miss and build again, failing closed. Mutant that fails it: the cap dropped.
func TestPinnedSetsAreCapped(test *testing.T) {
	test.Parallel()
	var sets []readSet
	for index := range keptSets + keptPinned + 3 {
		set := readSet{Key: fmt.Sprint(index)}
		if index >= keptSets {
			set.Pinned = "/trees/this/cache"
		}
		sets = append(sets, set)
	}
	kept := keptSetsOf(sets, "/trees/this/cache")
	if len(kept) != keptSets+keptPinned || kept[len(kept)-1].Key != fmt.Sprint(keptSets+keptPinned-1) {
		test.Fatalf(
			"kept %d sets, the oldest %q; want %d, the oldest %d",
			len(kept),
			kept[len(kept)-1].Key,
			keptSets+keptPinned,
			keptSets+keptPinned-1,
		)
	}
}

// A read set file keeps its newest keptSets sets and every older one pinned to its tree, and drops one pinned to
// another tree, a seed's carried in (#xjqwsad). Mutant that fails it: the pins ignored.
func TestAPinnedSetStaysInItsTreeAlone(test *testing.T) {
	test.Parallel()
	var sets []readSet
	for index := range keptSets + 3 {
		sets = append(sets, readSet{Key: fmt.Sprint(index)})
	}
	sets[keptSets].Pinned, sets[keptSets+1].Pinned = "/trees/this/cache", "/trees/other/cache"
	var kept []string
	for _, set := range keptSetsOf(sets, "/trees/this/cache") {
		kept = append(kept, set.Key)
	}
	if want := []string{"0", "1", "2", "3", fmt.Sprint(keptSets)}; !slices.Equal(kept, want) {
		test.Fatalf("kept %q, want %q", kept, want)
	}
}
