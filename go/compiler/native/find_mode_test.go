package native

import (
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache/location"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// Under the products settle's find pass (ADAMIC_BUILD_CACHE=find, location.FindOnly) the unit cache finds a unit's
// object it holds, never checking it cold, and on a miss compiles nothing and writes nothing into the cache. The miss
// is location.FindMissing, naming the unit, so the test that asked fails as a miss and the settle runs it for real.
//
// Mutant: the find mode guard in compileUnitAs taken out (red: the miss compiles, publishes an entry and returns no
// error).
// Not parallel: the cache's mode, the build cache and the output directory are variables of the process (test.Setenv).
func TestAFindModeUnitMissCompilesNothingAndWritesNothing(test *testing.T) {
	// A build cache of its own, writable, since with the output directory cleared every write goes to the build cache,
	// and a runner's may be read-only.
	test.Setenv("ADAMIC_BUILD_CACHE_DIR", test.TempDir())
	test.Setenv(location.OutputDirectoryVariable, "")
	test.Setenv("ADAMIC_BUILD_CACHE", "")
	compiler := unitKeyCompiler(test)
	common := []native_runtime.RuntimeFile{{Name: "units.h", Contents: []byte("#define VALUE 1\n")}}
	keying := testUnitKeying(test, unitFirst, common, unitKeyFlags, compiler, unitKeyEnvironment())
	directory := test.TempDir()
	built := compileUnitKey(test, unitKeyProbe("1"), common, unitKeyFlags, compiler, keying, directory)
	cache := filepath.Join(directory, "cache")
	before := findModeListing(test, cache)

	test.Setenv("ADAMIC_BUILD_CACHE", "find")
	found := compileUnitKey(test, unitKeyProbe("1"), common, unitKeyFlags, compiler, keying, directory)
	if found != built {
		test.Errorf("find mode found the unit the cache holds at %s, want %s", found, built)
	}
	object, missError := compileUnit(
		unitKeyProbe("2"),
		common,
		unitKeyFlags,
		compiler,
		keying,
		cache,
		directory,
		nil,
		false,
		io.Discard,
	)
	if missError == nil {
		test.Fatalf("find mode compiled the unit it missed, at %s", object)
	}
	if !strings.HasPrefix(missError.Error(), location.FindMissingMarker) ||
		!strings.Contains(missError.Error(), "native unit probe.c") {
		test.Errorf("the miss reads %q, want it to start %q and name the unit", missError, location.FindMissingMarker)
	}
	if after := findModeListing(test, cache); !maps.Equal(after, before) {
		test.Errorf("find mode changed the unit cache: %d entries before, %d after", len(before), len(after))
	}
}

// Under the products settle's find pass the main.c object cache finds an object it holds and copies it into the build,
// as a hit does, and on a miss compiles nothing and writes nothing into the cache. The miss is location.FindMissing,
// naming main.c's object, so the build fails as a miss and the settle runs its test for real.
//
// Mutant: the find mode guard in compileKeyed taken out (red: the miss compiles, stores an entry and links).
// Not parallel: each build names its log with test.Setenv (objectCacheBuild), and the cache's mode, the build cache and
// the output directory are variables of the process.
func TestAFindModeObjectMissCompilesNothingAndWritesNothing(test *testing.T) {
	// A build cache of its own, writable: with the output directory cleared, the runtime library is built into the
	// build cache, and a runner's may be read-only.
	test.Setenv("ADAMIC_BUILD_CACHE_DIR", test.TempDir())
	test.Setenv(location.OutputDirectoryVariable, "")
	test.Setenv("ADAMIC_BUILD_CACHE", "")
	library, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource(
		"",
		objectKeySource,
		native_runtime.Options{},
	)
	if runtimeLibraryForSourceError != nil {
		test.Fatal(runtimeLibraryForSourceError)
	}
	root := test.TempDir()
	cache := objectCaches(test, root, "main")
	if _, outcome := objectCacheBuild(
		test,
		root,
		"stored",
		&cache,
		objectKeySource,
		native_runtime.Options{},
		library,
		nil,
	); outcome != "miss" {
		test.Fatalf("the first build says %s", outcome)
	}
	before := findModeListing(test, filepath.Join(root, "main"))

	test.Setenv("ADAMIC_BUILD_CACHE", "find")
	if _, outcome := objectCacheBuild(
		test,
		root,
		"found",
		&cache,
		objectKeySource,
		native_runtime.Options{},
		library,
		nil,
	); outcome != "hit" {
		test.Errorf("find mode's build of the object the cache holds says %s, want hit", outcome)
	}
	jobserver, defaultJobserverError := native_runtime.DefaultJobserver()
	if defaultJobserverError != nil {
		test.Fatal(defaultJobserverError)
	}
	missed := filepath.Join(root, "missed")
	if createDirectoryError := os.Mkdir(missed, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	missError := linkOne(
		missed,
		"clang",
		objectKeySource+"int adamic_find_mode_moved;\n",
		missed+".program",
		native_runtime.Options{},
		native_runtime.Flags(native_runtime.Options{}),
		library,
		jobserver,
		nil,
		func(
			compile *exec.Cmd,
			source string,
			compileFlags []string,
			program string,
			jobserver *native_runtime.Jobserver,
		) error {
			keying, newObjectKeyingError := newObjectKeying(compile, source, compileFlags, program, jobserver)
			if newObjectKeyingError != nil {
				return newObjectKeyingError
			}
			return cache.compileKeyed(keying, compile, jobserver)
		},
		false,
	)
	if missError == nil || !strings.Contains(missError.Error(), location.FindMissingMarker+"native main.c object") {
		test.Errorf("the missed build says %v, want a miss naming main.c's object", missError)
	}
	if after := findModeListing(test, filepath.Join(root, "main")); !maps.Equal(after, before) {
		test.Errorf("find mode changed the object cache: %d entries before, %d after", len(before), len(after))
	}
}

// findModeListing is every path under directory with its mode, size and modification time: what a write anywhere in it
// changes.
func findModeListing(test *testing.T, directory string) map[string]string {
	test.Helper()
	listing := map[string]string{}
	walkError := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		info, infoError := entry.Info()
		if infoError != nil {
			return infoError
		}
		listing[path] = fmt.Sprintf("%s %d %d", info.Mode(), info.Size(), info.ModTime().UnixNano())
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	return listing
}
