package build_cache

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache/location"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// A repository of its own under the test's directory, so keys hash files the test controls.
func repository(test *testing.T) string {
	test.Helper()
	directory := test.TempDir()
	write(test, directory, "source/a.c", "int a;\n")
	write(test, directory, "source/b.c", "int b;\n")
	write(test, directory, "flags.txt", "-O2\n")
	return directory
}

func write(test *testing.T, root, name, content string) {
	test.Helper()
	path := filepath.Join(root, name)
	if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if writeError := os.WriteFile(path, []byte(content), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}

// writeExecutable writes a program this process will run. On Linux a process forked by a parallel test holds every
// descriptor open at its fork until it execs, so the program's own write descriptor can still be open in such a child
// when this process execs the program, and exec fails with `ETXTBSY` (go.dev/issue/22315; TestRequireArtifacts,
// #gh8v02z). Holding syscall.ForkLock for reading while the file is open keeps every fork out of that window. Running
// the program again on `ETXTBSY` would only hide the race.
func writeExecutable(test *testing.T, path, content string) {
	test.Helper()
	if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	syscall.ForkLock.RLock()
	writeError := os.WriteFile(path, []byte(content), 0o755)
	syscall.ForkLock.RUnlock()
	if writeError != nil {
		test.Fatal(writeError)
	}
}

func key(test *testing.T, root string, inputs Inputs) string {
	test.Helper()
	value, keyError := Key(root, inputs)
	if keyError != nil {
		test.Fatal(keyError)
	}
	return value
}

var base = Inputs{
	Name:      "port",
	Files:     []string{"source", "flags.txt"},
	Flags:     []string{"-DADAMIC"},
	Toolchain: []string{"clang 20.1.8"},
}

// Every input that can change a product changes its key: drop any of them from the hash and its subtest fails.
func TestEveryInputChangesTheKey(test *testing.T) {
	test.Parallel()
	changed := map[string]func(test *testing.T, root string) Inputs{
		"name": func(test *testing.T, root string) Inputs { in := base; in.Name = "port2"; return in },
		"flag": func(
			test *testing.T,
			root string,
		) Inputs {
			in := base
			in.Flags = []string{"-DADAMIC_TSGO"}
			return in
		},
		"flag order": func(test *testing.T, root string) Inputs {
			in := base
			in.Flags = []string{"-DADAMIC", "-O0"}
			return in
		},
		"toolchain": func(test *testing.T, root string) Inputs {
			in := base
			in.Toolchain = []string{"clang 21.0.0"}
			return in
		},
		"file list": func(
			test *testing.T,
			root string,
		) Inputs {
			in := base
			in.Files = []string{"source"}
			return in
		},
		"file content": func(
			test *testing.T,
			root string,
		) Inputs {
			write(test, root, "source/a.c", "int a2;\n")
			return base
		},
		"added file": func(test *testing.T, root string) Inputs { write(test, root, "source/c.c", ""); return base },
		"renamed file": func(test *testing.T, root string) Inputs {
			if renameError := os.Rename(
				filepath.Join(root, "source/b.c"),
				filepath.Join(root, "source/b2.c"),
			); renameError != nil {
				test.Fatal(renameError)
			}
			return base
		},
		"exec bit": func(test *testing.T, root string) Inputs {
			if changeModeError := os.Chmod(filepath.Join(root, "flags.txt"), 0o755); changeModeError != nil {
				test.Fatal(changeModeError)
			}
			return base
		},
		"empty directory": func(test *testing.T, root string) Inputs {
			if createDirectoryError := os.Mkdir(
				filepath.Join(root, "source", "empty"),
				0o755,
			); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
			return base
		},
	}
	for name, change := range changed {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			root := repository(test)
			before := key(test, root, base)
			if after := key(test, root, change(test, root)); after == before {
				test.Fatalf("changing the %s left the key %s", name, before)
			}
		})
	}
	test.Run("nothing changed", func(test *testing.T) {
		test.Parallel()
		root := repository(test)
		before := key(test, root, base)
		later := time.Now().Add(time.Hour)
		if changeTimesError := os.Chtimes(filepath.Join(root, "source/a.c"), later, later); changeTimesError != nil {
			test.Fatal(changeTimesError)
		}
		if after := key(test, root, base); after != before {
			test.Fatalf("a touched file with the same content moved the key: %s, then %s", before, after)
		}
	})
	test.Run("outside the repository", func(test *testing.T) {
		test.Parallel()
		root := repository(test)
		for _, name := range []string{"/etc/hosts", "../escape"} {
			in := base
			in.Files = []string{name}
			if _, keyError := Key(root, in); keyError == nil {
				test.Fatalf("input %s was accepted", name)
			}
		}
	})
}

// No product is keyed as an earlier version's was: Workshop's store held v1 trees' products under the very keys
// landable-6 asked for (relocating), and stamped v2 trees' under the keys landable-9b asked for (unstamped), each with
// other bytes (Oct 11), and v3 native products, which named their build directory, under the keys landable-11 asked for
// (placeless). v4 keyed a declared file by its sha256, v5 by its git blob id (git's, #r47fdtt), v6 a declared Go key's
// modules by their entries (modular, #xywf356): the same bytes, under keys of their own. A change to what a product
// holds for the same inputs, or to how its inputs are valued, is a new keyVersion, and this test names each one, so
// moving it is a decision. Mutants: keyVersion back to v1, v2, v3, v4 or v5.
func TestAKeyNamesHowProductsAreHeld(test *testing.T) {
	test.Parallel()
	root := repository(test)
	if keyVersion != "v6" {
		test.Fatalf(
			"keyVersion is %q: name the new version here, and why its products' bytes differ, in keyVersion's comment",
			keyVersion,
		)
	}
	now := key(test, root, base)
	for _, earlier := range []string{"v1", "v2", "v3", "v4", "v5"} {
		old, keyAtError := keyAt(earlier, root, base)
		if keyAtError != nil {
			test.Fatal(keyAtError)
		}
		if now == old {
			test.Fatalf("the same inputs key %s under %s and under %s", now, earlier, keyVersion)
		}
	}
}

// declaredTree is a tree a product declares whole: files, one of them executable, a nested directory and a link.
var declaredTree = map[string]string{
	"source/a.c":           "int a;\n",
	"source/b.c":           "int b;\n",
	"source/nested/run.sh": "#!/bin/sh\n",
	"flags.txt":            "-O2\n",
}

var declared = Inputs{Name: "port", Files: []string{"source", "flags.txt"}}

// plant writes declaredTree, with changes over it, under root: run.sh executable, source/link naming a.c.
func plant(test *testing.T, root string, changes map[string]string) {
	test.Helper()
	for name, content := range declaredTree {
		if changed, ok := changes[name]; ok {
			content = changed
		}
		write(test, root, name, content)
	}
	if changeModeError := os.Chmod(filepath.Join(root, "source/nested/run.sh"), 0o755); changeModeError != nil {
		test.Fatal(changeModeError)
	}
	if symlinkError := os.Symlink("a.c", filepath.Join(root, "source/link")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
}

// checkout is declaredTree committed in a repository of its own, every file older than git's racy margin and ours, so
// git's index names each one clean. git is told not to trust a change time, so a test can chmod a file without git
// reading it again to compare.
func checkout(test *testing.T) string {
	test.Helper()
	root := test.TempDir()
	plant(test, root, nil)
	old := time.Now().Add(-time.Hour)
	for name := range declaredTree {
		if changeTimesError := os.Chtimes(filepath.Join(root, name), old, old); changeTimesError != nil {
			test.Fatal(changeTimesError)
		}
	}
	gitIn(test, root, "init", "-q")
	gitIn(test, root, "config", "core.trustctime", "false")
	gitIn(test, root, "add", ".")
	gitIn(test, root, "commit", "-q", "-m", "tree")
	return root
}

// unpacked is declaredTree, with changes over it, as a source with no .git holds it: every file is hashed.
func unpacked(test *testing.T, changes map[string]string) string {
	test.Helper()
	root := test.TempDir()
	plant(test, root, changes)
	return root
}

// A declared directory's clean tracked file is valued by the id git's index holds, never read (#r47fdtt: cohere's
// files cost 5.7 s to read and hash on every hit). A file no one may read keys, and keys as an unpacked copy, which
// hashes every file, keys it. Its chmod sets its change time to now, so the test waits out the racy margin before it
// asks: no clock but the real one sets a ctime. Mutant: hashPath reading every file.
func TestADeclaredCleanFileIsValuedUnread(test *testing.T) {
	test.Parallel()
	root := checkout(test)
	unreadable := filepath.Join(root, "source/a.c")
	if changeModeError := os.Chmod(unreadable, 0); changeModeError != nil {
		test.Fatal(changeModeError)
	}
	test.Cleanup(func() {
		if changeModeError := os.Chmod(unreadable, 0o644); changeModeError != nil {
			test.Error(changeModeError)
		}
	})
	if _, readError := os.ReadFile(unreadable); readError == nil {
		test.Skip("this user reads a file with no permissions, so a file valued unread can't be told from one read")
	}
	time.Sleep(1100 * time.Millisecond)
	got, keyError := Key(root, declared)
	if keyError != nil {
		test.Fatalf("keying a clean tracked file read it: %v", keyError)
	}
	if want := key(test, unpacked(test, nil), declared); got != want {
		test.Fatalf("a checkout valued unread keys %s, an unpacked copy hashed keys %s", got, want)
	}
}

// A declared file whose working copy differs from git's index is hashed, never valued by the stale id: one git reports
// changed (its time still old, so only git's comparison says so), one changed after git was asked, and one changed
// after git was asked whose modification time was set back, which only its change time (ctime) says moved.
// Mutants: a dirty file taken by its index id; the change time not asked (the time set back takes the stale id).
func TestADeclaredDirtyFileIsHashed(test *testing.T) {
	test.Parallel()
	clean := key(test, checkout(test), declared)
	changed := map[string]string{"source/a.c": "int Z;\n"}
	want := key(test, unpacked(test, changed), declared)
	test.Run("before git was asked", func(test *testing.T) {
		test.Parallel()
		root := checkout(test)
		write(test, root, "source/a.c", changed["source/a.c"])
		older := time.Now().Add(-2 * time.Hour)
		if changeTimesError := os.Chtimes(filepath.Join(root, "source/a.c"), older, older); changeTimesError != nil {
			test.Fatal(changeTimesError)
		}
		if got := key(test, root, declared); got != want || got == clean {
			test.Fatalf(
				"a file git reports changed keys %s: its new content keys %s, its index id %s",
				got,
				want,
				clean,
			)
		}
	})
	test.Run("after git was asked", func(test *testing.T) {
		test.Parallel()
		root := checkout(test)
		if before := key(test, root, declared); before != clean {
			test.Fatalf("an unchanged checkout keys %s, another %s", before, clean)
		}
		write(test, root, "source/a.c", changed["source/a.c"])
		if got := key(test, root, declared); got != want {
			test.Fatalf("a file changed after git was asked keys %s, its new content %s", got, want)
		}
	})
	test.Run("after git was asked, its time set back", func(test *testing.T) {
		test.Parallel()
		root := checkout(test)
		if before := key(test, root, declared); before != clean {
			test.Fatalf("an unchanged checkout keys %s, another %s", before, clean)
		}
		write(test, root, "source/a.c", changed["source/a.c"])
		older := time.Now().Add(-2 * time.Hour)
		if changeTimesError := os.Chtimes(filepath.Join(root, "source/a.c"), older, older); changeTimesError != nil {
			test.Fatal(changeTimesError)
		}
		if got := key(test, root, declared); got != want {
			test.Fatalf(
				"a file changed after git was asked, its modification time set back, keys %s, its new content %s",
				got,
				want,
			)
		}
	})
}

// A checkout and an unpacked source of the same tree key the same: the checkout by its index's ids, the source by
// hashing every file as git hashes a blob, or with the .tracked manifest a Loom runner's source carries (which then
// keeps a shipped untracked file out) by its ids, here hashed still, every file written within a second of it. An exec
// bit is part of a file's value either way.
// Mutant: the exec bit dropped from the value.
func TestACheckoutAndItsUnpackedSourceKeyTheSame(test *testing.T) {
	test.Parallel()
	root := checkout(test)
	want := key(test, root, declared)
	if got := key(test, unpacked(test, nil), declared); got != want {
		test.Fatalf("an unpacked source keys %s, its checkout %s", got, want)
	}
	runner := unpacked(test, nil)
	write(test, runner, "source/node_modules/package/index.js", "module.exports = 1;\n")
	listing, outputError := toolchain.GitCommand("-C", root, "ls-tree", "-r", "-z", "--full-tree", "HEAD").Output()
	if outputError != nil {
		test.Fatal(outputError)
	}
	write(test, runner, ".tracked/files", string(listing))
	if got := key(test, runner, declared); got != want {
		test.Fatalf("a runner's source with its manifest keys %s, its checkout %s", got, want)
	}
	plain := unpacked(test, nil)
	if changeModeError := os.Chmod(filepath.Join(plain, "source/nested/run.sh"), 0o644); changeModeError != nil {
		test.Fatal(changeModeError)
	}
	if key(test, plain, declared) == want {
		test.Fatal("run.sh without its exec bit keys as the checkout does")
	}
}

// Products are cached under a test-owned directory, keyed in this repository (Get finds it from the working
// directory), with the census log captured.
func cached(test *testing.T) (string, string) {
	test.Helper()
	cache := test.TempDir()
	log := filepath.Join(test.TempDir(), "builds.log")
	test.Setenv("ADAMIC_BUILD_CACHE_DIR", cache)
	test.Setenv("ADAMIC_BUILD_LOG", log)
	test.Setenv("ADAMIC_BUILD_CACHE", "")
	// Products go to the test's cache itself, whatever output directory the process running the tests was given.
	test.Setenv(location.OutputDirectoryVariable, "")
	// The real store is never reached from a test; the store's own tests serve one.
	test.Setenv("ADAMIC_BUILD_STORE", "off")
	return cache, log
}

var thisPackage = Inputs{Name: "buildcache test", Files: []string{"go/compiler/build_cache/buildcache.go"}}

// Not parallel: cached calls test.Setenv for ADAMIC_BUILD_CACHE_DIR, ADAMIC_BUILD_LOG and ADAMIC_BUILD_CACHE.
func TestABuildRunsOncePerKey(test *testing.T) {
	_, log := cached(test)
	var builds int
	build := func(directory string) error {
		builds++
		return os.WriteFile(filepath.Join(directory, "product"), []byte("built"), 0o644)
	}
	first := Product(test, thisPackage, build)
	second := Product(test, thisPackage, build)
	if builds != 1 || first != second {
		test.Fatalf("%d builds, products %s and %s", builds, first, second)
	}
	if content, readError := os.ReadFile(
		filepath.Join(second, "product"),
	); readError != nil || string(content) != "built" {
		test.Fatalf("the product reads %q, %v", content, readError)
	}
	lines, readError := os.ReadFile(log)
	if readError != nil {
		test.Fatal(readError)
	}
	if got := strings.Fields(
		strings.ReplaceAll(string(lines), "\n", " "),
	); len(got) != 10 || got[3] != "miss" || got[8] != "hit" || got[1] != "buildcache_test" {
		test.Fatalf("census lines: %q", lines)
	}
}

// Not parallel: cached calls test.Setenv for ADAMIC_BUILD_CACHE_DIR, ADAMIC_BUILD_LOG and ADAMIC_BUILD_CACHE.
func TestAFailedBuildLeavesNothing(test *testing.T) {
	cache, _ := cached(test)
	failure := errors.New("clang failed")
	if _, getError := Get(thisPackage, func(directory string) error {
		if writeError := os.WriteFile(filepath.Join(directory, "half"), nil, 0o644); writeError != nil {
			test.Error(writeError)
		}
		return failure
	}); !errors.Is(getError, failure) {
		test.Fatalf("the build's error was lost: %v", getError)
	}
	for _, directory := range []string{cache, filepath.Join(cache, "local")} {
		// A failed build may never have made local/, which holds nothing then.
		entries, readDirectoryError := os.ReadDir(directory)
		if readDirectoryError != nil && !errors.Is(readDirectoryError, fs.ErrNotExist) {
			test.Fatal(readDirectoryError)
		}
		for _, entry := range entries {
			if entry.IsDir() && entry.Name() != "local" {
				test.Fatalf("a failed build left %s in %s", entry.Name(), directory)
			}
		}
	}
	var built bool
	Product(test, thisPackage, func(string) error { built = true; return nil })
	if !built {
		test.Fatal("the next call reused a failed build")
	}
}

// Not parallel: cached calls test.Setenv for ADAMIC_BUILD_CACHE_DIR, ADAMIC_BUILD_LOG and ADAMIC_BUILD_CACHE.
func TestUncachedModeBuildsEveryTime(test *testing.T) {
	cached(test)
	test.Setenv("ADAMIC_BUILD_CACHE", "off")
	var builds int
	build := func(string) error { builds++; return nil }
	first := Product(test, thisPackage, build)
	second := Product(test, thisPackage, build)
	if builds != 2 || first == second {
		test.Fatalf("%d builds, products %s and %s", builds, first, second)
	}
}

// Read mode finds a product by its read sets and never builds: a product with none, or another name key, is missing,
// named with its name key, why, the cache it looked in and every input as this machine keys them.
// Not parallel: newRig.
func TestReadModeNamesAMissingProductAndNeverBuilds(test *testing.T) {
	rig := newRig(test)
	_, log := cached(test)
	test.Setenv("ADAMIC_BUILD_CACHE_DIR", rig.cache)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() { rig.open(rig.pid, "source/a.c") })
	rig.settle(test)
	if _, readingError := reading(test, port); readingError != nil {
		test.Fatalf("read mode missed a settled product: %v", readingError)
	}
	elsewhere := port
	elsewhere.Flags = []string{"-DOTHER"}
	_, readingError := reading(test, elsewhere)
	if !errors.Is(readingError, ErrorNotBuilt) {
		test.Fatalf("a missing product read as %v, want ErrorNotBuilt", readingError)
	}
	missing := NameKey(rig.root, elsewhere)
	for _, want := range []string{
		"product port",
		missing[:12],
		"no traced build",
		rig.cache,
		"TestProduct_",
		"flag -DOTHER",
		"file source",
	} {
		if !strings.Contains(readingError.Error(), want) {
			test.Fatalf("the error doesn't name %q: %v", want, readingError)
		}
	}
	entries, readDirectoryError := os.ReadDir(rig.cache)
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), missing[:12]) {
			test.Fatalf("read mode left %s in the cache for the missing product", entry.Name())
		}
	}
	lines, readError := os.ReadFile(log)
	if readError != nil {
		test.Fatal(readError)
	}
	if !strings.Contains(string(lines), " missing ") {
		test.Fatalf("the census has no missing line: %q", lines)
	}
}

func repositoryRootForTest(test *testing.T) string {
	test.Helper()
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		test.Fatal(repositoryRootError)
	}
	return root
}

// Not parallel: cached calls test.Setenv for ADAMIC_BUILD_CACHE_DIR, ADAMIC_BUILD_LOG and ADAMIC_BUILD_CACHE.
func TestParallelCallersBuildOnce(test *testing.T) {
	cached(test)
	var builds atomic.Int32
	var group sync.WaitGroup
	products := make([]string, 8)
	for index := range products {
		group.Add(1)
		go func() {
			defer group.Done()
			directory, getError := Get(thisPackage, func(string) error {
				builds.Add(1)
				time.Sleep(50 * time.Millisecond)
				return nil
			})
			if getError != nil {
				test.Error(getError)
			}
			products[index] = directory
		}()
	}
	group.Wait()
	if builds.Load() != 1 {
		test.Fatalf("%d builds for one key", builds.Load())
	}
	for _, product := range products {
		if product != products[0] {
			test.Fatalf("products differ: %v", products)
		}
	}
}

// Settle places a settled build under the key a lookup in another process may be fetching into (#bcae1e2). placeSettled
// takes the key's lock as filled does, so it waits while the fill holds it, then finds the fill's product there: both
// end holding the product, and neither errs. Mutant: placeSettled without the lock places while the fill holds it.
func TestASettledPlacementWaitsForAFillOfItsKey(test *testing.T) {
	test.Parallel()
	cache := test.TempDir()
	productKey := strings.Repeat("ab", 32)
	product := filepath.Join(cache, productKey)
	settled := filepath.Join(cache, "pending", "trace", "name-key")
	write(test, settled, "product", "settled")
	filling, release := make(chan struct{}), make(chan struct{})
	var built bool
	var fillError error
	var group sync.WaitGroup
	group.Add(1)
	go func() {
		defer group.Done()
		_, built, fillError = filled(product, "inputs", func(scratch string) error {
			close(filling)
			<-release
			return os.WriteFile(filepath.Join(scratch, "product"), []byte("fetched"), 0o644)
		})
	}()
	<-filling
	placed := make(chan string, 1)
	go func() {
		placed <- placeSettled(cache, productKey, journalEntry{NameKey: "name-key", Directory: settled})
	}()
	// The window only watches for a placement that didn't wait: a slow box can let a placeSettled without the lock
	// through after it, a missed mutant, but can never fail one that waits for the lock.
	select {
	case directory := <-placed:
		close(release)
		group.Wait()
		test.Fatalf("placeSettled placed the settled build at %s while a fill held the key's lock", directory)
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	group.Wait()
	directory := <-placed
	if fillError != nil || !built {
		test.Fatalf("the fill: built %t, %v", built, fillError)
	}
	if directory != product {
		test.Fatalf("placeSettled returned %s, not the product at %s", directory, product)
	}
	if content, readError := os.ReadFile(
		filepath.Join(product, "product"),
	); readError != nil || string(content) != "fetched" {
		test.Fatalf("the product reads %q, %v", content, readError)
	}
	if _, statError := os.Stat(settled); !errors.Is(statError, fs.ErrNotExist) {
		test.Fatalf("the settled build's copy stayed at %s: %v", settled, statError)
	}
}

// A fill whose rename loses to a product another placer put there whole has found the product, not failed (#bcae1e2):
// it drops its scratch and says it didn't fill. Mutant: filled returns the rename's error, as it did, and the test that
// asked for the product failed with "file exists" while the product sat there.
func TestAFillThatLosesItsRenameFindsTheProduct(test *testing.T) {
	test.Parallel()
	cache := test.TempDir()
	product := filepath.Join(cache, strings.Repeat("cd", 32))
	placed, built, filledError := filled(product, "inputs", func(scratch string) error {
		write(test, product, "product", "placed")
		return os.WriteFile(filepath.Join(scratch, "product"), []byte("fetched"), 0o644)
	})
	if filledError != nil || built || placed != product {
		test.Fatalf("the fill that lost its rename: placed at %s, built %t, %v", placed, built, filledError)
	}
	if content, readError := os.ReadFile(
		filepath.Join(product, "product"),
	); readError != nil || string(content) != "placed" {
		test.Fatalf("the product reads %q, %v", content, readError)
	}
	entries, readDirectoryError := os.ReadDir(cache)
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".building-") {
			test.Fatalf("the losing fill left its scratch %s", entry.Name())
		}
	}
}

// A flag naming the tools root keys alike under every home a build runs under and every spelling the box gives the root
// (#zxq3k08, Node's ruling): a unit whose home moved spelled its sysroot flag absolute, /home/ahra/.adamic-tools/...,
// where ahra's spelled it ~/.adamic-tools/... (#y4kty3d). Here the box's root is a directory with a .adamic-tools link
// beside it, as on the house's boxes, and ADAMIC_TOOLS names the directory: the flag through either spelling, under the
// box user's home and under a unit's empty one, is <tools>/... all four ways. With ADAMIC_TOOLS unset it's ~ as before.
// Mutant that fails it: the candidates not resolved (compared as spelled), red on the .adamic-tools rows.
// Not parallel: points the home directory and ADAMIC_TOOLS at each layout's through test.Setenv.
func TestAToolsFlagKeysAlikeUnderEveryHomeAndSpelling(test *testing.T) {
	box, unit := test.TempDir(), test.TempDir()
	tools := filepath.Join(box, "adamic-tools")
	if createDirectoryError := os.MkdirAll(filepath.Join(tools, "wasi-sysroot"), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if symlinkError := os.Symlink("adamic-tools", filepath.Join(box, ".adamic-tools")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	repository := filepath.Join(test.TempDir(), "adamic")
	test.Setenv("ADAMIC_TOOLS", tools)
	for _, home := range []string{box, unit} {
		test.Setenv("HOME", home)
		for _, spelling := range []string{tools, filepath.Join(box, ".adamic-tools")} {
			if got := portable(
				repository,
				"--sysroot="+filepath.Join(spelling, "wasi-sysroot"),
			); got != "--sysroot=<tools>/wasi-sysroot" {
				test.Errorf("under home %s, the flag through %s keys as %q", home, spelling, got)
			}
		}
	}
	test.Setenv("ADAMIC_TOOLS", "")
	test.Setenv("HOME", box)
	if got := portable(
		repository,
		"--sysroot="+filepath.Join(tools, "wasi-sysroot"),
	); got != "--sysroot=~/adamic-tools/wasi-sysroot" {
		test.Errorf("with ADAMIC_TOOLS unset, the flag keys as %q, want it under ~ as before", got)
	}
}

// A key names what changes a product, never which machine computed it (#t37sw0f): the checkout's path, the home
// directory, the build cache and Go's -p share are spelled the same on every machine, and every flag that changes the
// output still moves the key. Each pair below is one machine against another; drop a rule from portable and its pair
// fails.
// Not parallel: points the home directory, the build cache and ADAMIC_TOOLS at each machine's through test.Setenv.
func TestAKeyNamesNoMachine(test *testing.T) {
	asMachine := func(home, root, value string) string {
		test.Setenv("HOME", home)
		test.Setenv("ADAMIC_BUILD_CACHE_DIR", filepath.Join("/srv", filepath.Base(home), "products"))
		// Each machine's toolchain is the one under its home here, never the ADAMIC_TOOLS of the process running the
		// test: a runner's unit carries the box's, which names one machine's home and not the other's
		// (TestAToolsFlagKeysAlikeUnderEveryHomeAndSpelling holds the <tools> spelling).
		test.Setenv("ADAMIC_TOOLS", "")
		return portable(root, value)
	}
	// Not a machine path: each path is portable's input as Workshop or a runner spells it, under a
	// home asMachine sets, never read from disk.
	for _, same := range []struct{ name, workshop, runner string }{
		{"the checkout's path", "repository=/home/ahra/work/adamic", "repository=/srv/runner/7/adamic"},
		{
			"a path inside the checkout",
			"main=/home/ahra/work/adamic/stage1/cohere/lint",
			"main=/srv/runner/7/adamic/stage1/cohere/lint",
		},
		{
			"the home directory",
			"CC=/home/ahra/adamic-tools/llvm/bin/clang",
			"CC=/home/cloud/adamic-tools/llvm/bin/clang",
		},
		{
			"another product, by its path",
			"main=/srv/ahra/products/0123abcd/main.ts",
			"main=/srv/cloud/products/0123abcd/main.ts",
		},
		{"GOFLAGS' -p share, last", "GOFLAGS=-buildvcs=false -trimpath -p=12", "GOFLAGS=-buildvcs=false -trimpath"},
		{
			"GOFLAGS' -p share, first",
			"GOFLAGS=-p=12 -buildvcs=false -trimpath",
			"GOFLAGS=-p=3 -buildvcs=false -trimpath",
		},
		{"GOFLAGS' -p share, alone", "GOFLAGS=-p=12", "GOFLAGS="},
		{"go env -json's GOFLAGS", `{"GOFLAGS": "-p=12 -trimpath"}`, `{"GOFLAGS": "-trimpath"}`},
		{"a go build argument", "arguments -trimpath -p 12 -tags=fancy", "arguments -trimpath -tags=fancy"},
	} {
		workshop := asMachine("/home/ahra", "/home/ahra/work/adamic", same.workshop)
		runner := asMachine("/home/cloud", "/srv/runner/7/adamic", same.runner)
		if workshop != runner {
			test.Errorf("%s: Workshop keys %q, a runner %q", same.name, workshop, runner)
		}
	}
	for _, kept := range []struct{ name, value string }{
		{"a longer name beside the checkout", "/srv/work/adamic-bench/x"},
		{"a path ending in the home directory's name", "/chroot/home/ahra"},
		{"-parallel", "-parallel=4"},
		{"-pgo", "-pgo=off"},
		{"-p with a path", "-p=./tsconfig.json"},
	} {
		if got := asMachine("/home/ahra", "/srv/work/adamic", kept.value); got != kept.value {
			test.Errorf("%s: %q became %q", kept.name, kept.value, got)
		}
	}
	// Not a machine path: each path is portable's input under a made-up Workshop home, never read from
	// disk.
	for _, moved := range []struct{ name, before, after string }{
		{"a tag", "GOFLAGS=-tags=plain -p=4", "GOFLAGS=-tags=fancy -p=4"},
		{"-trimpath", "GOFLAGS=-trimpath -p=4", "GOFLAGS=-p=4"},
		{"a C flag", "CGO_CFLAGS=-O1", "CGO_CFLAGS=-O2"},
		{"a path inside the tree", "main=/home/ahra/work/adamic/stage1/a", "main=/home/ahra/work/adamic/stage1/b"},
		{"a path outside the home and the tree", "CC=/usr/bin/clang", "CC=/opt/llvm/bin/clang"},
	} {
		if asMachine(
			"/home/ahra",
			"/home/ahra/work/adamic",
			moved.before,
		) == asMachine("/home/ahra", "/home/ahra/work/adamic", moved.after) {
			test.Errorf("changing %s left the value the same: %q and %q", moved.name, moved.before, moved.after)
		}
	}
	// A home of / would rewrite every absolute path: it is never a place.
	// Not a machine path: the path is portable's input under a home of /, never read from disk.
	if got := asMachine("/", "/home/ahra/work/adamic", "/usr/bin/clang"); got != "/usr/bin/clang" {
		test.Errorf("with HOME=/ a path became %q", got)
	}

	// Key itself: the same files under two checkouts, the name and each flag naming its own checkout and -p share,
	// one key; a source byte moves it.
	keyAs := func(home string, root string, share int) string {
		test.Setenv("HOME", home)
		return key(
			test,
			root,
			Inputs{Name: "port " + filepath.Join(root, "source/a.c"), Files: []string{"source", "flags.txt"},
				Flags: []string{
					"source-root=" + filepath.Join(root, "source"),
					fmt.Sprintf("GOFLAGS=-trimpath -p=%d", share),
				}, Toolchain: []string{"clang 20.1.8"}},
		)
	}
	one, two := repository(test), repository(test)
	// A submodule's .git file names its git directory by absolute path; an unpacked source has none.
	// Not a machine path: the gitdir is text in a tracked file the key hashes, never followed.
	write(test, one, "source/.git", "gitdir: /home/ahra/work/adamic/.git/modules/source\n")
	if workshop, runner := keyAs("/home/ahra", one, 12), keyAs("/home/cloud", two, 3); workshop != runner {
		test.Fatalf("one tree at %s and %s keyed %s and %s", one, two, workshop, runner)
	}
	write(test, two, "source/a.c", "int a2;\n")
	if keyAs("/home/ahra", one, 12) == keyAs("/home/cloud", two, 3) {
		test.Fatal("a changed source byte left the key the same")
	}
}

// A key hashes what the tree carries (#smkk3et): a checkout's untracked files, under its own repository or a
// submodule's, never key a product, so a checkout and an unpacked source of it (tracked files only, no .git) key the
// same. A tracked byte still moves the key, and a file named in Files counts whether or not git tracks it.
func TestAKeyHashesWhatTheTreeCarries(test *testing.T) {
	test.Parallel()
	git := func(directory string, arguments ...string) {
		test.Helper()
		command := toolchain.GitCommand(append(
			[]string{"-C", directory, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "init.defaultBranch=main"},
			arguments...,
		)...)
		if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
			test.Fatalf("git %v: %v\n%s", arguments, combinedOutputError, output)
		}
	}
	carried := map[string]string{
		"source/a.c":     "int a;\n",
		"source/b.c":     "int b;\n",
		"flags.txt":      "-O2\n",
		"module/inner.c": "int inner;\n",
	}
	checkout, unpacked := test.TempDir(), test.TempDir()
	for name, content := range carried {
		write(test, checkout, name, content)
		write(test, unpacked, name, content)
	}
	git(filepath.Join(checkout, "module"), "init", "-q")
	git(filepath.Join(checkout, "module"), "add", "inner.c")
	git(filepath.Join(checkout, "module"), "commit", "-q", "-m", "module")
	git(checkout, "init", "-q")
	git(checkout, "add", "source", "flags.txt", "module")
	for name, content := range map[string]string{
		"source/stray.txt":   "a note\n",
		"source/build/out.o": "leftover",
		"module/stray.tmp":   "x",
		"module/cache/entry": "y",
	} {
		write(test, checkout, name, content)
	}
	// A checkout whose submodule's files are linked in without its git directory: the repository above knows it only
	// as a gitlink, and every file under it counts.
	linked := test.TempDir()
	for name, content := range carried {
		write(test, linked, name, content)
	}
	git(filepath.Join(linked, "module"), "init", "-q")
	git(filepath.Join(linked, "module"), "add", "inner.c")
	git(filepath.Join(linked, "module"), "commit", "-q", "-m", "module")
	git(linked, "init", "-q")
	git(linked, "add", "source", "flags.txt", "module")
	if removeError := os.RemoveAll(filepath.Join(linked, "module", ".git")); removeError != nil {
		test.Fatal(removeError)
	}
	inputs := Inputs{Name: "port", Files: []string{"source", "flags.txt", "module"}}
	inSource := key(test, unpacked, inputs)
	if inCheckout := key(test, checkout, inputs); inCheckout != inSource {
		test.Fatalf("a checkout with untracked files keyed %s, its unpacked source %s", inCheckout, inSource)
	}
	if inLinked := key(test, linked, inputs); inLinked != inSource {
		test.Fatalf(
			"a checkout with its submodule's files linked in keyed %s, its unpacked source %s",
			inLinked,
			inSource,
		)
	}
	before := key(test, checkout, inputs)
	write(test, checkout, "module/inner.c", "int inner2;\n")
	if key(test, checkout, inputs) == before {
		test.Fatal("a tracked byte in a submodule left the key the same")
	}
	named := Inputs{Name: "port", Files: []string{"source/stray.txt"}}
	first := key(test, checkout, named)
	write(test, checkout, "source/stray.txt", "another note\n")
	if key(test, checkout, named) == first {
		test.Fatal("an untracked file named in Files isn't keyed")
	}
}

// go.work.sum is never keyed (Workshop's proof, Oct 10): go writes it during a run, so one checkout had it and
// another didn't, and the products naming it keyed apart, though it changes no build's output.
func TestGoWorkSumKeysNothing(test *testing.T) {
	test.Parallel()
	with, without := repository(test), repository(test)
	write(test, with, "go.work.sum", "golang.org/x/text v0.42.0 h1:x\n")
	keyed := key(test, with, Inputs{Name: "port", Files: []string{"source", "go.work.sum"}})
	if bare := key(test, without, Inputs{Name: "port", Files: []string{"source"}}); keyed != bare {
		test.Fatalf("a go.work.sum keyed %s, none %s", keyed, bare)
	}
	write(test, with, "source/go.work.sum", "another\n")
	if key(test, with, Inputs{Name: "port", Files: []string{"source", "go.work.sum"}}) != keyed {
		test.Fatal("a go.work.sum under a named directory moved the key")
	}
	if strings.Contains(describe(with, Inputs{Name: "port", Files: []string{"go.work.sum"}}), "go.work.sum") {
		test.Fatal("the recorded inputs name a go.work.sum the key doesn't read")
	}
}

// One tool installed under two prefixes reports the same, and a note on standard error (go downloading the tree's
// release the first time) never enters its report (#t37sw0f).
func TestAToolsReportNamesTheToolNotItsPlace(test *testing.T) {
	test.Parallel()
	report := func(prefix, note string) string {
		bin := filepath.Join(prefix, "bin")
		writeExecutable(
			test,
			filepath.Join(
				bin,
				"fakecc",
			),
			"#!/bin/sh\necho 'fakecc version 20.1.8'\necho \"resources: "+
				prefix+
				"/lib/fakecc/20\"\necho '"+
				note+
				"' >&2\n",
		)
		return Tool(filepath.Join(bin, "fakecc"), "--version")
	}
	workshop, runner := report(
		filepath.Join(test.TempDir(), "home/ahra/adamic-tools"),
		"fakecc: downloading 20.1.8",
	), report(filepath.Join(test.TempDir(), "opt/adamic-tools"), "")
	if workshop != runner ||
		!strings.Contains(workshop, "fakecc --version: fakecc version 20.1.8") ||
		!strings.Contains(workshop, "<fakecc>/lib/fakecc/20") {
		test.Fatalf("one tool under two prefixes reported\n%s\nand\n%s", workshop, runner)
	}
	// A tool that writes only to standard error is named by it.
	silent := filepath.Join(test.TempDir(), "quiet")
	writeExecutable(test, silent, "#!/bin/sh\necho 'quiet 1.0' >&2\n")
	if got := Tool(silent, "-v"); got != "quiet -v: quiet 1.0" {
		test.Fatalf("a tool reporting on standard error reported %q", got)
	}
}

// One tool run through two links reports the same: a runner's $ADAMIC_TOOLS/bin/clang, whose prefix is the start of
// the one the tool reports (adamic-tools/llvm), and Workshop's ~/.adamic-tools/bin/clang, a link to that directory
// (#94aa17s).
func TestAToolsReportIsTheSameThroughEitherLink(test *testing.T) {
	test.Parallel()
	home, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	tools := filepath.Join(home, "adamic-tools")
	writeExecutable(
		test,
		filepath.Join(tools, "llvm/bin/fakecc"),
		"#!/bin/sh\necho 'fakecc version 20.1.8'\necho \"resources: "+tools+"/llvm/lib/fakecc/20\"\n",
	)
	if createDirectoryError := os.MkdirAll(filepath.Join(tools, "bin"), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if symlinkError := os.Symlink(
		filepath.Join(tools, "llvm/bin/fakecc"),
		filepath.Join(tools, "bin/fakecc"),
	); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	if symlinkError := os.Symlink("adamic-tools", filepath.Join(home, ".adamic-tools")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	runner, workshop := Tool(
		filepath.Join(tools, "bin/fakecc"),
		"--resources",
	), Tool(filepath.Join(home, ".adamic-tools/bin/fakecc"), "--resources")
	if runner != workshop || !strings.Contains(runner, "resources: <fakecc>/lib/fakecc/20") {
		test.Fatalf("one tool through two links reported\n%s\nand\n%s", runner, workshop)
	}
}

// `GOTOOLCHAIN`, `GOROOT` and `GOTOOLDIR` name the release they select; a location is never valued (#t37sw0f).
func TestAGoSettingNamesTheReleaseNotThePolicy(test *testing.T) {
	test.Parallel()
	// Not a machine path: each path is goSetting's value to name, never read from disk, as a `GOROOT`
	// or `GOMODCACHE` under a Workshop home is spelled.
	for _, same := range [][2]string{
		{goSetting("GOTOOLCHAIN", "auto", "go1.27.1"), goSetting("GOTOOLCHAIN", "local", "go1.27.1")},
		{
			goSetting("GOROOT", "/home/ahra/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.1.linux-amd64", "go1.27.1"),
			goSetting("GOROOT", "/usr/local/go", "go1.27.1"),
		},
		{
			goSetting("GOMODCACHE", "/home/ahra/go/pkg/mod", "go1.27.1"),
			goSetting("GOMODCACHE", "/var/cache/go", "go1.27.1"),
		},
		{goSetting("GOWORK", "", "go1.27.1"), goSetting("GOWORK", "off", "go1.27.1")},
	} {
		if same[0] != same[1] {
			test.Errorf("%q and %q differ", same[0], same[1])
		}
	}
	if goSetting("GOTOOLCHAIN", "auto", "go1.27.1") == goSetting("GOTOOLCHAIN", "auto", "go1.27.2") {
		test.Error("two releases keyed the same")
	}
	if goSetting("CGO_ENABLED", "1", "go1.27.1") == goSetting("CGO_ENABLED", "0", "go1.27.1") {
		test.Error("CGO_ENABLED left the setting the same")
	}
}

// The same clang installed under two homes is one tool, and another version is another: the report keeps what
// names the tool and drops InstalledDir, the one line that says only where it is (#79thccs).
func TestAToolsReportDoesntDependOnWhereItIsInstalled(test *testing.T) {
	test.Parallel()
	report := func(version, home string) string {
		reported, toolReportError := toolReport(
			"clang version " +
				version +
				" (https://github.com/llvm/llvm-project 87f0227cb601)\n" +
				"Target: x86_64-unknown-linux-gnu\nThread model: posix\nInstalledDir: " +
				home +
				"/adamic-tools/llvm/bin\n",
		)
		if toolReportError != nil {
			test.Fatal(toolReportError)
		}
		return reported
	}
	if ahra, cloud := report("20.1.8", "/home/ahra"), report("20.1.8", "/root"); ahra != cloud {
		test.Fatalf("one clang under two homes reported\n%s\nand\n%s", ahra, cloud)
	}
	if report("20.1.8", "/home/ahra") == report("20.1.9", "/home/ahra") {
		test.Fatal("two clang versions reported the same")
	}
	if got := report("20.1.8", "/home/ahra"); strings.Contains(got, "InstalledDir") ||
		!strings.Contains(got, "Target: x86_64-unknown-linux-gnu") ||
		!strings.Contains(got, "Thread model: posix") {
		test.Fatalf("the report is %q", got)
	}
	if got, toolReportError := toolReport(
		"go version go1.27.1 linux/amd64\n",
	); toolReportError != nil || got != "go version go1.27.1 linux/amd64" {
		test.Fatalf("a one-line report became %q, %v", got, toolReportError)
	}
}

// A clang config file is keyed by what it holds and the files it names, never by where it sits (Node's rule on
// #t3rw158): the same clang and configs kept at two roots, the configs outside clang's installation so its prefix
// doesn't hide them, report one tool; a config edited, a config it includes edited, or the lld it names rewritten,
// each reports another, and one it can't read refuses the report. Mutants: the `Configuration file:` line's path left
// in, so the two roots report apart; a config's content dropped from its line, so an edited config reports the same; an
// unreadable config keyed as a line of the report.
func TestAClangConfigIsKeyedByWhatItHoldsNotWhereItSits(test *testing.T) {
	test.Parallel()
	report := func(edit func(configs string)) string {
		test.Helper()
		configs := test.TempDir()
		write(
			test,
			configs,
			"aarch64-linux-gnu.cfg",
			"# the target's own config\n--ld-path=<CFGDIR>/ld.lld\n@common.cfg\n",
		)
		write(test, configs, "common.cfg", "-fno-plt\n")
		write(test, configs, "ld.lld", "lld 20.1.8\n")
		if edit != nil {
			edit(configs)
		}
		clang := filepath.Join(test.TempDir(), "llvm", "bin", "fakeclang")
		writeExecutable(
			test,
			clang,
			"#!/bin/sh\necho 'clang version 20.1.8'\necho 'Target: aarch64-unknown-linux-gnu'\n"+
				"echo 'Configuration file: "+
				filepath.Join(configs, "aarch64-linux-gnu.cfg")+
				"'\n",
		)
		return Tool(clang, "--version")
	}
	one, other := report(nil), report(nil)
	if one != other ||
		strings.Contains(one, "aarch64-linux-gnu.cfg") ||
		!strings.Contains(one, "Configuration file: sha256 ") {
		test.Fatalf("the same clang and configs at two roots reported\n%s\nand\n%s", one, other)
	}
	for name, edit := range map[string]func(configs string){
		"the config edited": func(configs string) {
			write(test, configs, "aarch64-linux-gnu.cfg", "--ld-path=<CFGDIR>/ld.lld\n@common.cfg\n-DEDITED\n")
		},
		"the config it includes":     func(configs string) { write(test, configs, "common.cfg", "-fplt\n") },
		"the lld it names rewritten": func(configs string) { write(test, configs, "ld.lld", "lld 20.1.9\n") },
	} {
		if report(edit) == one {
			test.Errorf("%s, the report stayed\n%s", name, one)
		}
	}
	// A config clang names that can't be read refuses the report, naming the error alone.
	refused := report(func(configs string) {
		if removeError := os.Remove(filepath.Join(configs, "aarch64-linux-gnu.cfg")); removeError != nil {
			test.Fatal(removeError)
		}
	})
	if !strings.Contains(refused, "(reading clang's config ") || strings.Contains(refused, "clang version") {
		test.Errorf("an unreadable config, the report is\n%s\nwant it refused", refused)
	}
}

// Not parallel: Tool writes the package-level tools map.
func TestToolNamesItselfOnce(test *testing.T) {
	if value := Tool("go", "version"); !strings.HasPrefix(value, "go version: go version go") {
		test.Fatalf("Tool reported %q", value)
	}
	if value := Tool(
		"adamic-no-such-tool",
	); !strings.Contains(value, "adamic-no-such-tool: ") || !strings.Contains(value, "(") {
		test.Fatalf("a missing tool reported %q", value)
	}
}

// A product declaring a File outside the repository's root-relative names is refused on every path a build can take,
// with one message, before it builds: traced, where the key never hashes declared Files and an absolute one landed
// green twice (#j9st2ff, #y6ff7ea), as well as for this machine alone, cache off and read-only (#r7cb4bd). Mutant: the
// check after the traced path is taken.
// Not parallel: cached and each path's test.Setenv.
func TestADeclaredFileOutsideTheRepositoryIsRefusedOnEveryPath(test *testing.T) {
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		test.Fatal(repositoryRootError)
	}
	for _, name := range []string{filepath.Join(root, "go.mod"), "../outside", "internal/../../outside"} {
		want := fmt.Sprintf("input %q must be inside the repository, relative to its root", name)
		for _, path := range []struct{ name, cache, trace string }{
			{"this machine's key", "", ""},
			{"traced", "", test.TempDir()},
			{"cache off", "off", ""},
			{"read-only", "read", ""},
		} {
			cached(test)
			test.Setenv("ADAMIC_BUILD_CACHE", path.cache)
			test.Setenv("ADAMIC_BUILD_TRACE", path.trace)
			built := false
			_, getError := Get(
				Inputs{Name: "declares " + name, Files: []string{"go.mod", name}},
				func(string) error { built = true; return nil },
			)
			if getError == nil || getError.Error() != want || built {
				test.Errorf("%s, declaring %s: built %t, error %v, want %q", path.name, name, built, getError, want)
			}
		}
	}
}
