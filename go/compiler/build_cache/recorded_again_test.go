package build_cache

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// recorded gives thisPackage a read set in the current cache, as a traced build of it on Workshop would have (it read
// buildcache.go), and returns the key it gives on this tree.
func recorded(test *testing.T) string {
	test.Helper()
	root := repositoryRootForTest(test)
	cache, cacheDirectoryError := cacheDirectory()
	if cacheDirectoryError != nil {
		test.Fatal(cacheDirectoryError)
	}
	nameKey := NameKey(root, thisPackage)
	set := readSet{Entries: []readEntry{{Kind: "content", Path: "go/compiler/build_cache/buildcache.go"}}}
	evaluated, evaluateError := evaluate(root, cache, nameKey, set, 0, nil)
	if evaluateError != nil {
		test.Fatal(evaluateError)
	}
	set.Key = evaluated.key
	if recordReadsError := recordReads(cache, nameKey, thisPackage.Name, set); recordReadsError != nil {
		test.Fatal(recordReadsError)
	}
	return evaluated.key
}

// A product the cache's read sets name but the cache doesn't hold is built here, for this machine alone.
// Not parallel: points the build cache (ADAMIC_BUILD_CACHE_DIR, ADAMIC_BUILD_LOG) at this test through test.Setenv.
func TestAProductTheCacheNamesButLacksIsBuiltHere(test *testing.T) {
	cache, _ := cached(test)
	recorded(test)
	directory := Product(test, thisPackage, building("built here"))
	if content, readError := os.ReadFile(
		filepath.Join(directory, "product"),
	); readError != nil || string(content) != "built here" || !under(directory, filepath.Join(cache, "local")) {
		test.Fatalf("the product at %s reads %q, %v; want it built under local", directory, content, readError)
	}
}

// staleFinder fills the cache's read sets for thisPackage as a file whose oldest set (the last of keptSets) is the one
// that values to a product on this tree, though it stored another key, the shape #2dkn3fb left: three newer sets that
// find nothing here, each reading a different file. It returns the key the oldest set gives here.
func staleFinder(test *testing.T) (string, string, string) {
	test.Helper()
	root := repositoryRootForTest(test)
	cache, cacheDirectoryError := cacheDirectory()
	if cacheDirectoryError != nil {
		test.Fatal(cacheDirectoryError)
	}
	nameKey := NameKey(root, thisPackage)
	finder := readSet{
		Key:     strings.Repeat("0", 64),
		Entries: []readEntry{{Kind: "content", Path: "go/compiler/build_cache/buildcache.go"}},
	}
	evaluated, evaluateError := evaluate(root, cache, nameKey, finder, 0, nil)
	if evaluateError != nil {
		test.Fatal(evaluateError)
	}
	for _, set := range []readSet{
		finder,
		readOnly(test, root, cache, nameKey, "go/compiler/build_cache/audit.go"),
		readOnly(test, root, cache, nameKey, "go/compiler/build_cache/find.go"),
		readOnly(test, root, cache, nameKey, "go/compiler/build_cache/reads.go"),
	} {
		if recordReadsError := recordReads(cache, nameKey, thisPackage.Name, set); recordReadsError != nil {
			test.Fatal(recordReadsError)
		}
	}
	return cache, nameKey, evaluated.key
}

// readOnly is a set that reads path alone, under the key it gives here, which names no product in the cache.
func readOnly(test *testing.T, root, cache, nameKey, path string) readSet {
	test.Helper()
	set := readSet{Entries: []readEntry{{Kind: "content", Path: path}}}
	evaluated, evaluateError := evaluate(root, cache, nameKey, set, 0, nil)
	if evaluateError != nil {
		test.Fatal(evaluateError)
	}
	set.Key = evaluated.key
	return set
}

// cachedProduct lays a product under key in cache, as a build that settled there leaves one.
func cachedProduct(test *testing.T, cache, key string) {
	test.Helper()
	if createDirectoryError := os.MkdirAll(filepath.Join(cache, key), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if writeError := os.WriteFile(filepath.Join(cache, key, "product"), []byte("cached"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}

// readSetsOf is the bytes of nameKey's read sets file in cache.
func readSetsOf(test *testing.T, cache, nameKey string) []byte {
	test.Helper()
	content, readError := os.ReadFile(readsPath(cache, nameKey))
	if readError != nil {
		test.Fatal(readError)
	}
	return content
}

// pushOut records one set newer than every set in nameKey's file, as a later settlement of the product would.
func pushOut(test *testing.T, cache, nameKey string) {
	test.Helper()
	if recordReadsError := recordReads(
		cache,
		nameKey,
		thisPackage.Name,
		readOnly(test, repositoryRootForTest(test), cache, nameKey, "go/compiler/build_cache/settle.go"),
	); recordReadsError != nil {
		test.Fatal(recordReadsError)
	}
}

// A lookup that finds a product by a set that stored another key records that set again, first, under the key it found
// (#xaz1487, system_adamic's yes on #2dkn3fb), so a newer set that would have pushed it past the file's keptSets leaves
// it, and the product is still found. Found in the cache and found by Find alike. Mutants that each fail it: the set
// never recorded again (get's hit, Find's found); recorded again under the key it stored.
// Not parallel: points the build cache (ADAMIC_BUILD_CACHE_DIR, ADAMIC_BUILD_LOG) at this test through test.Setenv.
func TestTheSetThatFoundAProductUnderAnotherKeyIsRecordedAgainFirst(test *testing.T) {
	for _, how := range []string{"found in the cache", "found by Find"} {
		// Not parallel: cached sets ADAMIC_BUILD_CACHE_DIR and ADAMIC_BUILD_LOG through test.Setenv, and rerecorded is
		// the package's.
		test.Run(how, func(test *testing.T) {
			cached(test)
			rerecorded.Clear()
			cache, nameKey, key := staleFinder(test)
			switch how {
			case "found in the cache":
				cachedProduct(test, cache, key)
				Product(test, thisPackage, func(string) error { test.Fatal("built what the cache holds"); return nil })
			case "found by Find":
				cachedProduct(test, cache, key)
				if findings, findError := Find(
					[]string{nameKey},
				); findError != nil || findings[0].Outcome != FindingFound || findings[0].Key != key {
					test.Fatalf("Find: %+v, %v", findings, findError)
				}
			}
			file, loadReadsError := loadReads(cache, nameKey)
			if loadReadsError != nil ||
				len(file.Sets) != keptSets ||
				file.Sets[0].Key != key ||
				file.Sets[0].Entries[0].Path != "go/compiler/build_cache/buildcache.go" {
				test.Fatalf(
					"the file's sets after the lookup: %+v, %v; want the finding set first under %s",
					file.Sets,
					loadReadsError,
					key[:12],
				)
			}
			if file.Sets[0].Entries[0].Value == "" {
				test.Fatal("the set recorded again holds no value to name a miss by")
			}
			pushOut(test, cache, nameKey)
			directory := Product(
				test,
				thisPackage,
				func(string) error { test.Fatal("the product was lost once a newer set was recorded"); return nil },
			)
			if directory != filepath.Join(cache, key) {
				test.Fatalf("found at %s, want %s", directory, filepath.Join(cache, key))
			}
		})
	}
}

// A set that found its product under the key it stored, and any lookup in read mode, leave the file as it was: read
// mode never writes the cache's read sets, and a set that names its own product needs nothing recorded. Mutants that
// each fail it: read mode not asked; a set recorded again whatever key it gave.
// Not parallel: points the build cache (ADAMIC_BUILD_CACHE_DIR, ADAMIC_BUILD_LOG) at this test through test.Setenv.
func TestALookupThatFoundItsStoredKeyOrReadsOnlyLeavesTheFile(test *testing.T) {
	// Not parallel: cached sets ADAMIC_BUILD_CACHE_DIR and ADAMIC_BUILD_LOG, this subtest ADAMIC_BUILD_CACHE, all
	// through test.Setenv, and rerecorded is the package's.
	test.Run("read mode", func(test *testing.T) {
		cached(test)
		rerecorded.Clear()
		cache, nameKey, key := staleFinder(test)
		cachedProduct(test, cache, key)
		before := readSetsOf(test, cache, nameKey)
		test.Setenv("ADAMIC_BUILD_CACHE", "read")
		forgetHeldForLife()
		test.Cleanup(forgetHeldForLife)
		Product(test, thisPackage, func(string) error { test.Fatal("built in read mode"); return nil })
		if after := readSetsOf(test, cache, nameKey); !bytes.Equal(before, after) {
			test.Fatal("read mode wrote the read sets")
		}
	})
	// Not parallel: cached sets ADAMIC_BUILD_CACHE_DIR and ADAMIC_BUILD_LOG through test.Setenv, and rerecorded is the
	// package's.
	test.Run("its own key", func(test *testing.T) {
		cached(test)
		rerecorded.Clear()
		key := recorded(test)
		cache, cacheDirectoryError := cacheDirectory()
		if cacheDirectoryError != nil {
			test.Fatal(cacheDirectoryError)
		}
		nameKey := NameKey(repositoryRootForTest(test), thisPackage)
		cachedProduct(test, cache, key)
		before := readSetsOf(test, cache, nameKey)
		Product(test, thisPackage, func(string) error { test.Fatal("built what the cache holds"); return nil })
		if after := readSetsOf(test, cache, nameKey); !bytes.Equal(before, after) {
			test.Fatal("a set that found its own key was recorded again")
		}
	})
}
