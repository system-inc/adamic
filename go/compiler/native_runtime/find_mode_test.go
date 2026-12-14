package native_runtime

import (
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache/location"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Under the products settle's find pass (ADAMIC_BUILD_CACHE=find, location.FindOnly) the runtime archive cache finds
// an archive it holds as it always does, and on a miss compiles nothing and writes nothing: no lock, no build
// directory, no entry. The miss is location.FindMissing, naming the archive's key, so the test that asked fails as a
// miss and the settle runs it for real.
//
// Mutant: the find mode guard in CachedRuntime taken out (red: the miss compiles, publishes an entry and returns no
// error).
// Not parallel: the cache's mode and output directory are variables of the process (test.Setenv).
func TestAFindModeRuntimeMissBuildsAndWritesNothing(test *testing.T) {
	compiler, pathError := toolchain.Path("clang")
	if pathError != nil {
		test.Fatal(pathError)
	}
	test.Setenv(location.OutputDirectoryVariable, "")
	test.Setenv("ADAMIC_BUILD_CACHE", "")
	cache := filepath.Join(test.TempDir(), "cache")
	held := []RuntimeFile{{"answer.c", []byte("int answer(void) { return 42; }\n")}}
	built, cachedRuntimeError := CachedRuntime(held, Flags(Options{}), compiler, "test compiler", cache, io.Discard)
	if cachedRuntimeError != nil {
		test.Fatal(cachedRuntimeError)
	}
	before := cacheListing(test, cache)

	test.Setenv("ADAMIC_BUILD_CACHE", "find")
	found, foundError := CachedRuntime(held, Flags(Options{}), compiler, "test compiler", cache, io.Discard)
	if foundError != nil || found != built {
		test.Errorf("find mode looked up the archive the cache holds: %q, %v; want %s", found, foundError, built)
	}
	missing := []RuntimeFile{{"answer.c", []byte("int answer(void) { return 43; }\n")}}
	library, missError := CachedRuntime(missing, Flags(Options{}), compiler, "test compiler", cache, io.Discard)
	if missError == nil {
		test.Fatalf("find mode built the archive it missed, at %s", library)
	}
	if !strings.HasPrefix(missError.Error(), location.FindMissingMarker) ||
		!strings.Contains(missError.Error(), "native runtime archive ") {
		test.Errorf(
			"the miss reads %q, want it to start %q and name the archive",
			missError,
			location.FindMissingMarker,
		)
	}
	if after := cacheListing(test, cache); !maps.Equal(after, before) {
		test.Errorf("find mode changed the runtime cache: %d entries before, %d after", len(before), len(after))
	}
}

// cacheListing is every path under directory with its mode, size and modification time: what a write anywhere in it
// changes.
func cacheListing(test *testing.T, directory string) map[string]string {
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
