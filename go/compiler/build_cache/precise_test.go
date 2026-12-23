package build_cache

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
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
		if !errors.Is(readingError, ErrorNotBuilt) || !strings.Contains(readingError.Error(), change.named) {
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
// only nameable reads is settled and recorded, so the refusal is what stops it.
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
		// Not parallel: newRig changes the working directory (test.Chdir), repositoryRoot and the build environment.
		test.Run(name, func(test *testing.T) {
			rig := newRig(test)
			test.Setenv("ADAMIC_BUILD_TRACED_ONLY", "on")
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
				if len(settlement.Settled) != 1 || len(file.Sets) != 1 {
					test.Fatalf(
						"a nameable build: settled %q, refused %q, read sets %+v",
						settlement.Settled,
						settlement.Refused,
						file.Sets,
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
	writeExecutable(test, filepath.Join(tools, "bin", "clang"), "#!/bin/sh\necho clang version 20.1.8\n")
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
// (go/compiler/native's runtimeKey, system headers included), as Go's build cache does, so a native build reading a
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
	if !errors.Is(readingError, ErrorNotBuilt) ||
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
	); !errors.Is(readingError, ErrorNotBuilt) ||
		!strings.Contains(readingError.Error(), "product "+built["header"].NameKey) {
		test.Fatalf("port, built from the old header, read as %v", readingError)
	}
}

// Away from a trace a product is built as before, for this machine alone: keyed by its declared Files and never found
// by a runner's read mode. Only Workshop's tree builder, ADAMIC_BUILD_TRACED_ONLY=on, refuses to build outside a trace.
// Not parallel: newRig.
func TestAnUntracedMachineBuildsOnlyForItself(test *testing.T) {
	newRig(test)
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	test.Setenv("ADAMIC_BUILD_TRACED_ONLY", "")
	test.Setenv("ADAMIC_BUILD_CACHE_DIR", test.TempDir())
	local := Product(test, port, building("local"))
	if !strings.Contains(local, string(filepath.Separator)+"local"+string(filepath.Separator)) {
		test.Fatalf("a local build is at %s", local)
	}
	never := func(string) error { test.Fatal("a local product was built twice"); return nil }
	if again := Product(test, port, never); again != local {
		test.Fatalf("a local hit found %s, want %s", again, local)
	}
	if _, readingError := reading(
		test,
		port,
	); !errors.Is(readingError, ErrorNotBuilt) || !strings.Contains(readingError.Error(), "no traced build") {
		test.Fatalf("read mode found a local product: %v", readingError)
	}
	test.Setenv("ADAMIC_BUILD_TRACED_ONLY", "on")
	test.Setenv("ADAMIC_BUILD_CACHE_DIR", test.TempDir())
	if _, getError := Get(
		port,
		func(string) error { test.Fatal("the tree builder built untraced"); return nil },
	); !errors.Is(getError, ErrorUntraced) {
		test.Fatalf("the tree builder outside a trace: %v, want ErrorUntraced", getError)
	}
}

// ADAMIC_BUILD_TRACED_ONLY takes on or nothing: any other value stops the lookup and names the setting, so a misspelled
// one never lets an untraced build through. Mutant: any other value read as unset.
// Not parallel: newRig.
func TestAMisspelledTracedOnlyIsRefused(test *testing.T) {
	newRig(test)
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	for _, setting := range []string{"off", "ON", "1", "traced"} {
		test.Setenv("ADAMIC_BUILD_TRACED_ONLY", setting)
		_, getError := Get(
			port,
			func(string) error { test.Fatalf("%q let an untraced build through", setting); return nil },
		)
		if getError == nil || !strings.Contains(getError.Error(), "ADAMIC_BUILD_TRACED_ONLY") {
			test.Errorf("%q: %v, want a refusal that names the setting", setting, getError)
		}
	}
}

// The recipe is the binary's linked packages: this test binary's own package by its files, test files included, and
// listing, a dependency by the files compiled into the binary and never its test files (#c2chyab), the modules it
// reaches by their entries (#xywf356); a binary that names no package can't be keyed. Mutant: every package's test
// files taken.
// Not parallel: go list runs in the repository.
func TestTheRecipeIsTheBinarysLinkedPackages(test *testing.T) {
	root := repositoryRootForTest(test)
	found := recipeOf(root, journalEntry{Package: "github.com/system-inc/adamic/go/compiler/build_cache.test"})
	if found.reason != "" {
		test.Fatal(found.reason)
	}
	for _, want := range []readEntry{
		{Kind: "content", Path: "go/compiler/build_cache/reads.go"},
		{Kind: "content", Path: "go/compiler/build_cache/precise_test.go"},
		{Kind: "listing", Path: "go/compiler/build_cache"},
		{Kind: moduleGraphEntryKind, Path: "work"},
		{Kind: "content", Path: "go/compiler/toolchain/toolchain.go"},
	} {
		if !slices.Contains(found.entries, want) {
			test.Errorf("the recipe lacks %+v", want)
		}
	}
	// The graph's entry holds the root go.mod's module and go lines, which its content entry held, so either moved
	// still moves the recipe's key.
	if graph := treeValue(root, moduleGraphEntryKind, "work"); !strings.Contains(
		graph,
		"\ngo.mod\n\tmodule github.com/system-inc/adamic\n\tgo ",
	) {
		test.Errorf("the recipe's module graph entry doesn't hold the root go.mod's lines: %q", graph)
	}
	if testFile := (readEntry{
		Kind: "content",
		Path: "go/compiler/toolchain/toolchain_test.go",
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
// to the package's directory it was one (`go/compiler/build_cache/<GOCACHE>/…-d`, valued absent), so every product a
// builder settled keyed its Go cache's location: 1,271 of 1,271 in Server's comparison against Workshop. Mutant: the
// absolute name joined to the package's directory again.
// Not parallel: go list runs in the repository, under `GOCACHE` set through test.Setenv.
func TestTheRecipeIsTheSameWhereverGosBuildCacheSits(test *testing.T) {
	root := repositoryRootForTest(test)
	var recipes [][]readEntry
	caches := []string{test.TempDir(), filepath.Join(test.TempDir(), "elsewhere", "gocache")}
	for _, cache := range caches {
		test.Setenv("GOCACHE", cache)
		found := recipeOf(root, journalEntry{Package: "github.com/system-inc/adamic/go/compiler/build_cache.test"})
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
	); !errors.Is(readingError, ErrorNotBuilt) || !strings.Contains(readingError.Error(), "content source/a.c") {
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
	); !errors.Is(readingError, ErrorNotBuilt) || !strings.Contains(readingError.Error(), "link alias.c") {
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
	); !errors.Is(readingError, ErrorNotBuilt) || !strings.Contains(readingError.Error(), "tools/run.sh") {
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
	); !errors.Is(readingError, ErrorNotBuilt) || !strings.Contains(readingError.Error(), "link tools/link-to-run") {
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
	); !errors.Is(readingError, ErrorNotBuilt) || !strings.Contains(readingError.Error(), "content selector.txt") {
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
