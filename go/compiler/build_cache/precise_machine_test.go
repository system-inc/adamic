package build_cache

import (
	"crypto/md5"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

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
	); !errors.Is(readingError, ErrorNotBuilt) || !strings.Contains(readingError.Error(), "system "+stdio) {
		test.Fatalf("libc6-dev upgraded and port read as %v", readingError)
	}
	status("2.39-0ubuntu8")
	// Edited in place, the package's version unchanged: dpkg's md5 no longer matches, so it is keyed by its content.
	write(test, system, "include/stdio.h", "int printf(const char *, ...); /* patched */")
	if _, readingError := reading(
		test,
		port,
	); !errors.Is(readingError, ErrorNotBuilt) || !strings.Contains(readingError.Error(), "system "+stdio) {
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
	); !errors.Is(readingError, ErrorNotBuilt) || !strings.Contains(readingError.Error(), "system "+crt) {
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
	); !errors.Is(readingError, ErrorNotBuilt) || !strings.Contains(readingError.Error(), "settings binary") {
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
// with such a name is keyed, never refused as untracked (Home's dry run, Oct 11: go/tests/oracle/testdata/walking/é.txt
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
// where tracked.Git's own look refused css_numbers and css_strings). Mutant: the look outside keying.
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

// The census log (ADAMIC_BUILD_LOG) is build_cache's own bookkeeping, as the trace's journal is: a build that reads or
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
// does it at typescript_printer's size in a few lookups a read: 76,958 reads against 75,696 entries settled for over 20
// minutes on home-6's dry run (Oct 11). Each read looks itself up and then each directory above it, so the lookups are
// never more than the reads times their deepest path and two; meeting every entry for every read is the entries times
// the reads. Mutants: an entry with a slash covering itself; an entry covering a name it only starts like; a read
// meeting every entry.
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
	// withinLookups holds a drift's lookups to the reads times their deepest path and two.
	withinLookups := func(reads []string, lookups int) {
		deepest := 0
		for _, name := range reads {
			deepest = max(deepest, strings.Count(name, "/")+1)
		}
		if bound := len(reads) * (deepest + 2); lookups > bound {
			test.Fatalf("%d reads at most %d deep made %d lookups, over %d", len(reads), deepest, lookups, bound)
		}
	}
	for _, each := range cases {
		got, lookups := declaredDriftCounted(each.declared, each.reads)
		if want := declaredDriftByScan(each.declared, each.reads); !reflect.DeepEqual(got, want) {
			test.Fatalf("declared %q, reads %q:\ngot  %+v\nwant %+v", each.declared, each.reads, got, want)
		}
		withinLookups(each.reads, lookups)
	}
	declared, reads = nil, nil
	for index := range 76_000 {
		declared = append(declared, fmt.Sprintf("corpus/%d/%d.ts", index%400, index))
		reads = append(reads, fmt.Sprintf("corpus/%d/%d.ts", index%400, index+index%2))
	}
	_, lookups := declaredDriftCounted(declared, reads)
	withinLookups(reads, lookups)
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
		// Not WriteProgram: the digest reads its mode, and nothing runs it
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
// void: typescript_printer's mutant corpora were found whole, their Go oracle was never named, so no tree shipped it).
// Here port reads header, which reads base. Found in the cache or fetched from the store, the same. Mutants: the
// upstreams valued and never journaled; only a set's own upstreams named, never theirs; a fetch journaling its key's
// upstreams as none.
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
