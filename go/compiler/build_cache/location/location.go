// Package location is where the build cache lives on this machine. It is a package of its own so go/compiler/native,
// which every Adamic compiler links, keeps its caches under the same directory build_cache keeps products in without
// linking build_cache itself (testing, net/http and the tracer come with it).
//
// A process may write somewhere else than it reads (OutputDirectoryVariable): Loom's tree builder runs a candidate's
// product tests as a user that can't write the build cache, and copies what they wrote into it afterwards. Then every
// write goes to the output directory, and every lookup reads the output directory first and the build cache after it,
// each holding what it holds at the same relative path.
package location

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// OutputDirectoryVariable names the directory a process writes every product, read set and native cache entry to, when
// that isn't the build cache. Unset or empty, the process writes to the build cache, as it always has.
const OutputDirectoryVariable = "ADAMIC_BUILD_OUTPUT_DIR"

// FindMissingMarker starts every find mode miss (FindMissing, and build_cache's ErrorNotFound), so the products settle
// can count the misses among the tests that failed. The settle skips a test only when it passed, said FindHitMarker at
// least once and said this never.
const FindMissingMarker = "build_cache find: "

// FindHitMarker starts the line build_cache's Product, LeanProduct and LeanProductOf log for each product find mode
// finds, naming it, its name key and its key. A product test whose pass says none found nothing through build_cache, so
// its pass proves no product of its in place, and the settle runs it for real. A lookup with no test to log to (Get,
// LeanGet, BuiltAhead, and every native cache) says nothing, so a test that finds only through them settles too.
const FindHitMarker = "build_cache find hit: "

// FindOnly says whether this process runs under ADAMIC_BUILD_CACHE=find, the products settle's find pass
// (go/setup/sandboxed-job.sh): every cache under these roots, build_cache's and the native ones beside it, finds what
// it holds and on a miss builds nothing and writes nothing, failing with FindMissing instead, so a product test that
// passes there found its products in place.
func FindOnly() bool {
	return os.Getenv("ADAMIC_BUILD_CACHE") == "find"
}

// FindMissing is a find mode miss of what, a cache's entry named so a reader can tell it from another: its text starts
// with FindMissingMarker, so the products settle counts the test that fails on it as a miss and settles it for real.
func FindMissing(what string) error {
	return fmt.Errorf("%s%s is missing here, and ADAMIC_BUILD_CACHE=find builds nothing", FindMissingMarker, what)
}

// BuildCache is ADAMIC_BUILD_CACHE_DIR, or the user cache directory's adamic-build. In a sandbox (ADAMIC_SANDBOX=1) it
// is ADAMIC_BUILD_CACHE_DIR or an error: products are never written under a home the sandbox didn't declare.
func BuildCache() (string, error) {
	if directory := os.Getenv("ADAMIC_BUILD_CACHE_DIR"); directory != "" {
		return filepath.Abs(directory)
	}
	if toolchain.Sandboxed() {
		return "", errors.New(
			"ADAMIC_SANDBOX=1 keeps products only where ADAMIC_BUILD_CACHE_DIR says, and ADAMIC_BUILD_CACHE_DIR is unset",
		)
	}
	user, userCacheDirectoryError := os.UserCacheDir()
	if userCacheDirectoryError != nil {
		return "", userCacheDirectoryError
	}
	return filepath.Join(user, "adamic-build"), nil
}

// Output is where this process writes: ADAMIC_BUILD_OUTPUT_DIR made absolute, or the build cache (BuildCache) when it
// is unset. A sandbox allows it whenever it is set, since then the sandbox named it; the build cache keeps its own
// rule. Making the directory is the writer's, as making the build cache is.
func Output() (string, error) {
	if directory := os.Getenv(OutputDirectoryVariable); directory != "" {
		return filepath.Abs(directory)
	}
	return BuildCache()
}

// Roots are the directories a lookup reads, in order: the output directory, then the build cache, or one directory when
// they are the same, as they are while ADAMIC_BUILD_OUTPUT_DIR is unset.
func Roots() ([]string, error) {
	output, outputError := Output()
	if outputError != nil {
		return nil, outputError
	}
	cache, buildCacheError := BuildCache()
	if buildCacheError != nil {
		return nil, buildCacheError
	}
	if cache == output {
		return []string{output}, nil
	}
	return []string{output, cache}, nil
}

// ReadPlaces is where a lookup reads path: for a path at or under one of Roots, the same place under each root, in
// their order, so what the output directory holds is read before what the build cache holds; any other path, and every
// path while ADAMIC_BUILD_OUTPUT_DIR is unset, alone. A root is matched as Roots spells it.
func ReadPlaces(path string) []string {
	if os.Getenv(OutputDirectoryVariable) == "" {
		return []string{path}
	}
	roots, rootsError := Roots()
	if rootsError != nil || len(roots) == 1 {
		return []string{path}
	}
	for _, root := range roots {
		relative, ok := within(root, path)
		if !ok {
			continue
		}
		places := make([]string, len(roots))
		for index, each := range roots {
			places[index] = filepath.Join(each, relative)
		}
		return places
	}
	return []string{path}
}

// WritePlace is where path is written: the same place under the output directory, for a path at or under one of Roots,
// so nothing is ever written in a build cache this process only reads; any other path, where it is.
func WritePlace(path string) string {
	return ReadPlaces(path)[0]
}

// within is path relative to root, when it is root or under it.
func within(root, path string) (string, bool) {
	cleaned := filepath.Clean(path)
	if cleaned == root {
		return ".", true
	}
	if rest, ok := strings.CutPrefix(
		cleaned,
		strings.TrimSuffix(root, string(filepath.Separator))+string(filepath.Separator),
	); ok {
		return rest, true
	}
	return "", false
}
