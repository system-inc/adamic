package whole_suite

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/system-inc/steward-go/source/steward"
)

// Loom's runner may lay a job's caches in layers: a shared view main's own fill alone promotes into, read-only, and
// the job's own layer, which takes every write and goes with the job. Go's comes as `GOCACHE` and `GOCACHEPROG`, the
// runner's cache program reading the layer and then the shared view and writing the layer alone; every other cache as
// `LOOM_CACHE_<NAME>_SHARED` and `LOOM_CACHE_<NAME>_LAYER`. The suite's script sources the image's environment.sh,
// whose setup env.sh unsets `GOCACHEPROG`, and then sandboxed-job.sh, which sets `ADAMIC_BUILD_CACHE_DIR` in the
// job's scratch, so each cache the runner laid is handed to the script as arguments and laid back over both
// (goCacheScript, productCacheScript). Go would otherwise write its own layout into the layer `GOCACHE` names, which
// the runner's promotion never reads, and every product would build from nothing.

// goCacheProgramVariable and goCacheVariable are Go's cache program and its cache directory, as the runner sets them.
const (
	goCacheProgramVariable = "GOCACHEPROG"
	goCacheVariable        = "GOCACHE"
)

// productCacheName is the name Loom's runner lays adamic's product cache under, go/compiler/build_cache's: a name of
// lowercase letters and digits alone, so its two variables are `LOOM_CACHE_PRODUCTS_SHARED` and
// `LOOM_CACHE_PRODUCTS_LAYER` (cacheVariables).
const productCacheName = "products"

// cacheVariables are the two variables the runner binds the cache it lays under name by: its shared view's and its
// layer's, as loom-node's job_body.CacheVariables spells them.
func cacheVariables(name string) (string, string) {
	prefix := "LOOM_CACHE_" + strings.ToUpper(name)
	return prefix + "_SHARED", prefix + "_LAYER"
}

// runnerCaches are the caches the runner laid for the job, as a script takes them, each "" for one it didn't lay:
// Go's cache program and the cache directory beside it, exactly as the runner set them, and the product cache's shared
// view and layer.
type runnerCaches struct {
	goCache        string
	goCacheProgram string
	productsShared string
	productsLayer  string
}

// runnerCachesOf reads the runner's caches through lookup, as os.LookupEnv reads the process's. Go's is taken whenever
// `GOCACHEPROG` names a program, with `GOCACHE` as the runner set it beside it, and never with one of the step's own.
// The product cache is taken as layeredCacheOf takes one; a product cache that doesn't hold is answered with why, for
// the step to say, and the suite settles its products from nothing, as with none laid.
func runnerCachesOf(lookup func(name string) (string, bool)) (runnerCaches, error) {
	caches := runnerCaches{}
	if program, _ := lookup(goCacheProgramVariable); program != "" {
		caches.goCacheProgram = program
		caches.goCache, _ = lookup(goCacheVariable)
	}
	shared, layer, layeredError := layeredCacheOf(productCacheName, lookup)
	if layeredError != nil {
		return caches, layeredError
	}
	caches.productsShared = shared
	caches.productsLayer = layer
	return caches, nil
}

// layeredCacheOf is the shared view and the layer of the cache the runner lays under name, read through lookup, each
// cleaned, both "" when the runner laid neither. The cache is taken only with both its variables absolute paths, and
// different ones, since a write must never land in the shared view; one that doesn't hold is answered with why, and
// neither is taken.
func layeredCacheOf(name string, lookup func(name string) (string, bool)) (string, string, error) {
	sharedVariable, layerVariable := cacheVariables(name)
	shared, _ := lookup(sharedVariable)
	layer, _ := lookup(layerVariable)
	switch {
	case shared == "" && layer == "":
		return "", "", nil
	case shared == "" || layer == "":
		return "", "", fmt.Errorf("%s is %q and %s is %q, and the runner lays both or neither", sharedVariable,
			shared, layerVariable, layer)
	case !filepath.IsAbs(shared) || !filepath.IsAbs(layer):
		return "", "", fmt.Errorf("%s is %q and %s is %q, and each must be an absolute path", sharedVariable, shared,
			layerVariable, layer)
	case filepath.Clean(shared) == filepath.Clean(layer):
		return "", "", fmt.Errorf("%s and %s both name %s, and the layer takes the writes the shared view never "+
			"does", sharedVariable, layerVariable, shared)
	}
	return filepath.Clean(shared), filepath.Clean(layer), nil
}

// stepRunnerCaches is runnerCachesOf's caches, with a product cache it didn't take said on stepName's output.
func stepRunnerCaches(
	stepContext *steward.Context,
	stepName string,
	lookup func(name string) (string, bool),
) runnerCaches {
	caches, notTaken := runnerCachesOf(lookup)
	if notTaken != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the runner's product cache isn't taken, so products settle "+
			"from nothing: %v\n", stepName, notTaken)
	}
	return caches
}

// goCacheArguments are Go's cache as goCacheScript takes it, two arguments.
func (caches runnerCaches) goCacheArguments() []string {
	return []string{caches.goCache, caches.goCacheProgram}
}

// productCacheArguments are the product cache as productCacheScript takes it, two arguments.
func (caches runnerCaches) productCacheArguments() []string {
	return []string{caches.productsShared, caches.productsLayer}
}

// goCacheScript lays the runner's Go cache back once the image's environment.sh has unset its program, handed
// goCacheArguments as the script's arguments from first on: `GOCACHEPROG` as the runner set it, and `GOCACHE` too
// when the runner set one. With no program named it does nothing, and go builds as it did without it. said opens the
// line it says, on standard error.
func goCacheScript(first int, said string) string {
	return fmt.Sprintf(`if [ -n "${%[2]d}" ]; then
	export %[4]s="${%[2]d}"
	if [ -n "${%[1]d}" ]; then export %[3]s="${%[1]d}"; fi
	echo "%[5]s: go's cache is the runner's: %[3]s=${%[3]s-} %[4]s=$%[4]s" >&2
fi
`, first, first+1, goCacheVariable, goCacheProgramVariable, said)
}

// productCacheScript lays the runner's product cache over the one sandboxed-job.sh set, handed
// productCacheArguments as the script's arguments from first on: go/compiler/build_cache reads products from the
// shared view (`ADAMIC_BUILD_CACHE_DIR`) and writes every product it makes to the layer (`ADAMIC_BUILD_OUTPUT_DIR`).
// With no shared view named it does nothing, and the products settle in the step's scratch as they did without it.
// said opens the line it says, on standard error.
func productCacheScript(first int, said string) string {
	return fmt.Sprintf(`if [ -n "${%[1]d}" ]; then
	export ADAMIC_BUILD_CACHE_DIR="${%[1]d}" ADAMIC_BUILD_OUTPUT_DIR="${%[2]d}"
	echo "%[3]s: products are read from the runner's ADAMIC_BUILD_CACHE_DIR=$ADAMIC_BUILD_CACHE_DIR" \
		"and written to its ADAMIC_BUILD_OUTPUT_DIR=$ADAMIC_BUILD_OUTPUT_DIR" >&2
fi
`, first, first+1, said)
}
