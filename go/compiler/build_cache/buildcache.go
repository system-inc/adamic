// Package build_cache is the one home for build products tests need: the checker archive, stage 0, Go oracle
// binaries, a port's native build. Each product is addressed by what can change it, built once per address and
// reused, so a test's time starts after the fetch (@system_adamic's ruling on the 30 s rule, Oct 8).
//
// A product's address is its name key (its name, flags and tool reports) and the read set its last traced build
// measured, valued on the tree at hand (reads.go, #vt46geg): a change misses only the products that read it. A product
// is found by the cache's read sets, which a runner's cache holds as Loom's tree index unpacked them. Only Workshop's
// tree builder (ADAMIC_BUILD_STORE=traced, under cmd/traced) builds traced, and only a settled traced build is placed
// under its key (settle.go). Every other miss builds as before, for this machine alone: keyed by the declared Files,
// never found by a read set, and never failing for want of a trace.
//
// A product on disk is always complete: it is filled in a private directory and placed whole by rename, so a failed
// build leaves nothing. ADAMIC_BUILD_CACHE=off builds every time into a fresh directory: the uncached proof mode,
// which is what lands main. ADAMIC_BUILD_CACHE=read never builds: a runner's mode, whose products and read sets arrive
// built (ErrorNotBuilt). ADAMIC_BUILD_CACHE=find never builds or writes either: the products settle's look, which finds
// each product a test keys, wherever this machine would have it, or fails the test (ErrorNotFound). The cache is local
// to the machine (ADAMIC_BUILD_CACHE_DIR, or the user cache directory's adamic-build), and a miss there fetches from
// the shared store by the keys its read sets give (store.go). A process whose ADAMIC_BUILD_OUTPUT_DIR names another
// directory reads the cache and never writes it: everything it makes goes there, at the place it would have in the
// cache, and every lookup reads there first (location.Output, location.Roots).
package build_cache

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache/location"
	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Product returns the directory holding the product built from inputs, failing the test if it can't be built.
func Product(test testing.TB, inputs Inputs, build func(directory string) error) string {
	test.Helper()
	return product(test, inputs, build, nil)
}

// LeanProduct is Product for a build that takes nothing from its caller but inputs: everything it uses is a file
// inputs.Files names or what it reads while it builds. Under the trace its read set is its own (#mmpt615): what its
// process and the processes it starts read while it builds, and every file inputs.Files names, never what the test
// read before it, which a test's shards differ by. Only callers build_cache reviews make that promise
// (leanCallers, held by a test): a closure over a test's own bytes would be keyed without them.
func LeanProduct(test testing.TB, inputs Inputs, build func(directory string) error) string {
	test.Helper()
	return product(test, inputs, build, leanCalled(1))
}

// Handed is a lean build's Inputs, which key it, and the Paths it's handed, which never do (#zb9268t, Node's and Tests'
// rulings): machine paths (a file the test wrote, an install a variable names) whose content the build's window keys as
// it reads them. A read the window can only record by its spelling would key per box and per run, so Settle refuses a
// handed build whose set keys a read at or under a handed path or its process's temporary directory by its spelling
// (refusedHandedRead). It's declared here, never in a make file, so adding it rekeys nothing.
type Handed struct {
	Inputs Inputs
	Paths  []string
}

// LeanProductOf is LeanProduct for a build that is a function of what it's handed alone: build is a top-level function
// of its package, named, never a function literal, so it takes nothing from its caller but handed (held by
// TestOnlyReviewedPackagesBuildLean, its package one of leanCallers). It's keyed by its own window and handed.Inputs'
// Files, never by what its test read before it (#zb9268t: keys that moved between two cold builds of one commit).
func LeanProductOf(test testing.TB, handed Handed, build func(handed Handed, directory string) error) string {
	test.Helper()
	lean := leanCalled(1)
	if lean != nil {
		lean.handed = handedRoots(handed.Paths)
	}
	return product(test, handed.Inputs, func(directory string) error { return build(handed, directory) }, lean)
}

// handedRoots are paths as absolute, clean roots, the places a handed build's reads may not be keyed under by their
// spelling.
func handedRoots(paths []string) []string {
	roots := []string{}
	for _, path := range paths {
		if absolute, absolutePathError := filepath.Abs(path); absolutePathError == nil {
			roots = append(roots, filepath.Clean(absolute))
		}
	}
	return roots
}

// LeanGet is Get for a lean build (LeanProduct).
func LeanGet(inputs Inputs, build func(directory string) error) (string, error) {
	directory, _, getError := get(inputs, build, leanCalled(1), false)
	return directory, getError
}

// A leanBuild is a build Settle keys by its own window (LeanProduct). A lean build's window counts a file its test
// wrote before the window as an input, never as the build's own output.
//
// caller is the lean caller whose package holds the build's code, as an import path (leanCalled), or "" when it is
// build_cache's own: Settle keys a lean build by the recipe of the code that makes it (leanRecipeOf, #earlycut), never
// by the recipe of the test binary that settled it.
type leanBuild struct {
	caller string
	// handed is a LeanProductOf build's handed paths, as absolute roots, nil for any other lean build: Settle refuses
	// one whose set records an absolute read under them or its process's temporary directory.
	handed []string
}

// leanCalled is the lean build its caller asks for, skip frames above leanCalled's own: built from build_cache's code,
// or from the package that called, when it's one of leanCallers. Any other package's build isn't lean (nil): its code
// is unreviewed, so it keeps the settling binary's whole recipe.
func leanCalled(skip int) *leanBuild {
	pc, _, _, ok := runtime.Caller(skip + 1)
	if !ok {
		return nil
	}
	return leanBuildOf(functionPackage(runtime.FuncForPC(pc).Name()))
}

// leanKeysOff is Loom's switch while a lean hole is open (#earlycut, Node's ruling on Mentat's M4): no build is lean
// (leanBuildOf) and no lookup matches a lean read set (lookupProduct), so every product is keyed by its whole recipe
// again, built or found: a mass rekey.
func leanKeysOff() bool {
	return os.Getenv("ADAMIC_BUILD_LEAN") == "off"
}

// modulePath is the repository's module, the prefix of every package of it as go names one.
const modulePath = "github.com/system-inc/adamic"

// leanCallers are the packages outside build_cache that may build lean (LeanProduct, LeanGet, LeanProductOf), each
// reviewed to take nothing from its caller but its Inputs: native's runtime archives, whose sources are the runtime's
// files; go/compiler/lower's native agreement binaries, each a LeanProductOf build of its C and its archive through
// native.BuildLean, whose reach runtime_products' census holds (TestTheLeanBuildReachesOnlyItsDeclaredFiles, #egjbcre),
// and their C, a LeanProductOf build running the stage 0 compiler it's handed over the package's programs
// (TestTheAgreementCBuildReachesOnlyItsDeclaredFiles); and go/progress/adapted_tree's adapted tree, a LeanProductOf
// build of the TypeScript source and the two installs it's handed, settled by its own package's binary, never lane's,
// whose census holds its reach to its one file and build_cache's slice
// (TestTheAdaptedTreeBuildReachesOnlyItsDeclaredFile), and whose runtime reads, apply.py's and node's, are its window's
// (TestAHandedBuildsUndeclaredReadIsKeyedByItsWindow); and go/tests/oracle's counts table, a shard at a time, each a
// LeanProductOf build of the rows file go/tests/oracle writes, clang, the checkout and the counted archives it's
// handed, through native.BuildLean, settled by oracle's sequential TestProduct_CountMeasurements tests (#a4frknq).
//
// Each is keyed by its window and the settling binary's whole recipe, unless it names its census: the tests that prove
// its build reaches nothing its key doesn't hold, which open the lean recipe to it (leanRecipeTaken, #gr5y0yf item 1,
// Node's ruling: per caller, the census the gate, each test named and checked by
// TestEveryLeanCallersCensusIsATestOfItsPackage). A caller naming none fails closed, to the whole recipe.
// runtime_products names one: its archives' build is native_runtime.RuntimeRequest.Build, handed its jobserver as a
// value (#yzwm4rj), and everything that decides an archive's bytes is in its Inputs (runtime_products.Inputs: the
// runtime's files, every flag and the IR's tags as the request's portable parts, the compiler and archiver by their
// reports). Its census is two tests, each named, since each holds half of that: the build's reach to the files its key
// declares (TestTheRuntimeBuildReachesOnlyItsDeclaredFiles), and what the path to it reads, the jobserver and every
// package variable among them (TestTheArchivesBuildPathReadsOnlyWhatItsKeyHolds), so neither goes without failing the
// guard. count_products names one too, its two tests the same halves: a count's build reaches only its declared files
// (TestTheCountBuildReachesOnlyItsDeclaredFiles), and its path from every exported function reads nothing its key
// doesn't hold (TestTheCountProductsPathReadsOnlyWhatItsKeyHolds), its key's other inputs each held by a test of their
// own, the rows file's digest, the harness, the runtime's sources, the counted flags, clang's report and the platform.
var leanCallers = []leanCaller{
	{packageDirectory: "go/compiler/native/agreement_products"},
	{
		packageDirectory: "go/compiler/native/runtime_products",
		census: leanCensus{packageDirectory: "go/compiler/native/runtime_products", tests: []string{
			"TestTheRuntimeBuildReachesOnlyItsDeclaredFiles",
			"TestTheArchivesBuildPathReadsOnlyWhatItsKeyHolds",
		}},
	},
	{
		packageDirectory: "go/tests/oracle/count_products",
		census: leanCensus{packageDirectory: "go/tests/oracle/count_products", tests: []string{
			"TestTheCountBuildReachesOnlyItsDeclaredFiles",
			"TestTheCountProductsPathReadsOnlyWhatItsKeyHolds",
		}},
	},
	{packageDirectory: "go/progress/adapted_tree"},
}

// leanBuildOf is the lean build caller, a package's import path, asks for: build_cache's own, a reviewed lean caller's
// (leanCallers), or none.
func leanBuildOf(caller string) *leanBuild {
	switch {
	case leanKeysOff():
		// Loom's switch while a lean mismatch is open (#earlycut's sampled key check): every product keys by the whole
		// recipe, read once at a tree's start, since build-trees sets it there.
		return nil
	case caller == buildcachePackage:
		return &leanBuild{}
	case slices.ContainsFunc(
		leanCallers,
		func(reviewed leanCaller) bool {
			return reviewed.packageDirectory == strings.TrimPrefix(caller, modulePath+"/")
		},
	):
		return &leanBuild{caller: caller}
	}
	return nil
}

// functionPackage is the import path of the package defining the function a symbol names, as the runtime spells it
// (github.com/system-inc/adamic/go/compiler/native/runtime_products.Build.func1).
func functionPackage(symbol string) string {
	slash := strings.LastIndex(symbol, "/")
	if dot := strings.Index(symbol[slash+1:], "."); dot >= 0 {
		return symbol[:slash+1+dot]
	}
	return symbol
}

// A leanCaller is one of leanCallers: its package, by its directory from the tree's root, and its census, naming no
// test when it names none.
type leanCaller struct {
	packageDirectory string
	census           leanCensus
}

// A leanCensus is the tests proving a lean caller's build reaches nothing its key doesn't hold: the package whose tests
// hold it, by its directory from the tree's root, and each test's name.
type leanCensus struct {
	packageDirectory string
	tests            []string
}

// leanRecipeTaken says whether a windowed lean build of caller's, an import path, "" for build_cache's own, is keyed by
// the lean recipe (leanRecipeOf): build_cache's own always, a lean caller's only when its census names a test
// (leanCallers), and anything else never.
func leanRecipeTaken(caller string) bool {
	if caller == "" {
		return true
	}
	index := slices.IndexFunc(
		leanCallers,
		func(reviewed leanCaller) bool { return modulePath+"/"+reviewed.packageDirectory == caller },
	)
	return index >= 0 && len(leanCallers[index].census.tests) > 0
}

// ErrorNotBuilt is a product missing under ADAMIC_BUILD_CACHE=read, the mode of a machine that runs tests and never
// builds: Workshop's loom build-tree runs every TestProduct_ test and ships the cache it filled, and a runner reads it.
// A miss there is a product no TestProduct_ test builds, or a key this machine computes differently from Workshop, and
// the error names the product, its key and every input that keyed it, so either reads as what it is.
var ErrorNotBuilt = errors.New("not built")

// ErrorNotFound is a product missing under ADAMIC_BUILD_CACHE=find (location.FindOnly): its test fails without building
// it, and the products settle then runs that test for real. Its message starts with location.FindMissingMarker.
var ErrorNotFound = errors.New("not found")

func product(test testing.TB, inputs Inputs, build func(directory string) error, lean *leanBuild) string {
	test.Helper()
	directory, line, getError := get(inputs, build, lean, false)
	if line != "" {
		test.Log(line)
	}
	if errors.Is(getError, ErrorNotBuilt) || errors.Is(getError, ErrorNotFound) {
		test.Fatal(getError)
	}
	if getError != nil {
		test.Fatalf("build %s: %v", inputs.Name, getError)
	}
	return directory
}

// Get is Product for TestMain and tools.
func Get(inputs Inputs, build func(directory string) error) (string, error) {
	directory, _, getError := get(inputs, build, nil, false)
	return directory, getError
}

// BuiltAhead looks up inputs' product exactly as Get does and never builds it: on a miss it returns missing, the error
// a behavior test or its driver gives for a product that wasn't built ahead. A BuiltAhead lookup never audits, neither
// a listed local hit (ADAMIC_BUILD_AUDIT_KEYS) nor a sampled fetch, since its only build is that refusal, and an audit
// of a find read as a failed rebuild of a product that was there under its key (#v08876: go/internal/worker's wasm
// mutants find the compiler they built a moment before, and Builder's lean check listed it under 0.8.876's rekey). The
// lookup that builds the product audits it, so a tree still checks what it built. Every lookup whose only build is a
// "not built ahead" refusal is a BuiltAhead (go/command/adamic_gate/parallel_census's
// TestNoLookupThatOnlyRefusesGoesThroughGet).
func BuiltAhead(inputs Inputs, missing error) (string, error) {
	directory, _, getError := get(inputs, func(string) error { return missing }, nil, true)
	if errors.Is(getError, missing) {
		return directory, missedBecause(inputs, getError)
	}
	return directory, getError
}

// missedBecause is refusal, a lookup's own refusal, with what the lookup that missed knew and the refusal dropped: the
// name key's first 12 characters and why no read set under it valued to a product here (found.why), asked again of the
// cache as it is now. The four ways a miss happens read differently: no traced build recorded a set under the name key;
// a set is refused (lean keys off, or a product it reads reads it back); a set's values moved, naming how many entries
// of each kind and the first 8; or its values are as recorded and no product is cached under the key it gives. Without
// them a refused lookup read the same under all four (tree 07b01c1c, Dec 5: 27 go/internal/worker tests failed on a
// compiler their owner had built, and nothing said which). refusal stays its error (errors.Is).
func missedBecause(inputs Inputs, refusal error) error {
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		return fmt.Errorf("%w (why isn't known: the repository's root: %w)", refusal, repositoryRootError)
	}
	cache, cacheDirectoryError := cacheDirectory()
	if cacheDirectoryError != nil {
		return fmt.Errorf("%w (why isn't known: the build cache's directory: %w)", refusal, cacheDirectoryError)
	}
	var nameKey string
	var looked found
	var lookedError error
	keying(func() {
		nameKey = NameKey(root, inputs)
		looked, lookedError = productFor(root, cache, nameKey, 0, nil)
	})
	why := looked.why
	switch {
	case lookedError != nil:
		why = "its read sets couldn't be looked up: " + lookedError.Error()
	case looked.directory != "":
		why = "a second look found it, so it was settled after the first"
	case why == "":
		why = "no read set under the name key values to a key with a product here"
	}
	return fmt.Errorf("%w (name key %s: %s)", refusal, nameKey[:min(12, len(nameKey))], why)
}

// ErrorUntraced is a product Workshop's tree builder (ADAMIC_BUILD_STORE=traced) would build outside cmd/traced: what
// it builds is for every runner, so it must be keyed by what its build read, and building untraced there is refused.
var ErrorUntraced = errors.New("ADAMIC_BUILD_STORE=traced builds only under cmd/traced")

// get finds or builds inputs' product; a lean build takes nothing from its caller (LeanProduct), so Settle keys it by
// its own window, and nil is any other. finding is a BuiltAhead lookup, whose build only refuses, so it never audits
// (BuiltAhead).
func get(inputs Inputs, build func(directory string) error, lean *leanBuild, finding bool) (string, string, error) {
	started := time.Now()
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		return "", "", repositoryRootError
	}
	// A declared File the machine's own key can't hash is refused here, before the build takes a path: a traced build
	// keys by what it reads and never hashes its declared Files, so an absolute one was green in Loom's trees and red
	// on every untraced build after it landed (lint's jsx owners, #j9st2ff; markdown_blocks' answers, #y6ff7ea;
	// #r7cb4bd).
	for _, name := range inputs.Files {
		if declaredFileError := declaredFile(name); declaredFileError != nil {
			return "", "", declaredFileError
		}
	}
	var nameKey string
	keying(func() { nameKey = NameKey(root, inputs) })
	// Every build site, uncached, traced or for this machine alone, builds through relocating, and every directory
	// returned is held under its name key: a product names itself and every other product by name key (relative.go).
	relocatingBuild := relocating(inputs, nameKey, build)
	if os.Getenv("ADAMIC_BUILD_CACHE") == "off" {
		directory, temporaryDirectoryError := os.MkdirTemp("", "adamic-build-")
		if temporaryDirectoryError != nil {
			return "", "", temporaryDirectoryError
		}
		if traceDirectory() == "" {
			if buildError := relocatingBuild(directory); buildError != nil {
				return "", "", buildError
			}
			return holding(nameKey, directory), record(inputs.Name, "uncached", "off", started), nil
		}
		// Traced and uncached (main's own gate on Workshop): built fresh, and settled from where it was built.
		_, id, tracedBuildError := tracedBuild(root, inputs, directory, relocatingBuild)
		if tracedBuildError != nil {
			return "", "", tracedBuildError
		}
		journalBuilt(root, inputs, nameKey, id, directory, lean)
		return holding(nameKey, directory), record(inputs.Name, "uncached", "off", started), nil
	}
	if location.FindOnly() {
		return findOnly(root, inputs, nameKey, started)
	}
	// Where this process writes products; every lookup below reads there first, then in the build cache when that is
	// another directory (location.ReadPlaces).
	cache, cacheDirectoryError := cacheDirectory()
	if cacheDirectoryError != nil {
		return "", "", cacheDirectoryError
	}
	var described string
	var looked found
	var productForError error
	keying(func() {
		described = describe(root, inputs)
		looked, productForError = productFor(root, cache, nameKey, 0, nil)
	})
	if productForError != nil {
		return "", "", productForError
	}
	// Only the cache's own read sets give a product's keys: the store holds products by key, never read sets, so a name
	// key the cache holds no read set for has nothing to fetch (Oct 14: asking the store for read sets was 96.7% of its
	// billed reads, every one a 404).
	if looked.directory != "" {
		listed, auditListedError := auditListed(nameKey)
		if auditListedError != nil {
			return "", "", auditListedError
		}
		if listed && !finding {
			if auditHitError := auditHit(
				looked.key,
				inputs.Name,
				looked.directory,
				relocatingBuild,
			); auditHitError != nil {
				return "", "", auditHitError
			}
		}
		journalFound(nameKey, inputs.Name, looked.directory, looked.upstreams)
		rerecord(cache, nameKey, inputs.Name, looked.refound)
		return holding(nameKey, looked.directory), record(inputs.Name, looked.key, "hit", started), nil
	}
	if storeAddress() != "" {
		for index, key := range looked.keys {
			outcome := "fetched"
			product, _, filledError := filled(filepath.Join(cache, key), described, func(scratch string) error {
				if fetchError := fetch(key, scratch); fetchError != nil {
					return fetchError
				}
				// An audit rebuilds, so it runs only where building may: under a trace.
				if traceDirectory() != "" && !finding && auditing() {
					outcome = "audited"
					return audit(key, inputs.Name, scratch, relocatingBuild)
				}
				return nil
			})
			if errors.Is(filledError, errorNotStored) {
				note("store %s %s: %v", inputs.Name, key[:12], filledError)
				continue
			}
			if filledError != nil {
				return "", "", filledError
			}
			journalFound(nameKey, inputs.Name, product, looked.keyUpstreams[index])
			rerecord(cache, nameKey, inputs.Name, looked.keyRefound[index])
			return holding(nameKey, product), record(inputs.Name, key, outcome, started), nil
		}
	}
	switch {
	case os.Getenv("ADAMIC_BUILD_CACHE") == "read":
		return "", record(inputs.Name, nameKey, "missing", started), fmt.Errorf(
			"product %s (name key %s) is %w: %s, in %s, and ADAMIC_BUILD_CACHE=read reads products and never builds them; its package's TestProduct_ test builds it, on Workshop under a trace. Its inputs, as this machine keys them:\n%s",
			inputs.Name,
			nameKey[:12],
			ErrorNotBuilt,
			looked.why,
			strings.Join(location.ReadPlaces(cache), " and "),
			described,
		)
	case traceDirectory() != "":
		// Built here under the trace, and found by every process under it, until Settle keys it by what it read.
		var id string
		product, built, filledError := filled(filepath.Join(
			pendingDirectory(cache),
			nameKey,
		), described, func(scratch string) error {
			var tracedBuildError error
			_, id, tracedBuildError = tracedBuild(root, inputs, scratch, relocatingBuild)
			return tracedBuildError
		})
		if filledError != nil {
			return "", "", filledError
		}
		outcome := "hit"
		if built {
			journalBuilt(root, inputs, nameKey, id, product, lean)
			outcome = "miss"
		} else {
			journal(journalEntry{Event: "found", NameKey: nameKey, Directory: product})
		}
		return holding(nameKey, product), record(inputs.Name, nameKey, outcome, started), nil
	case treeBuilder():
		return "", record(inputs.Name, nameKey, "untraced", started), fmt.Errorf(
			"product %s (name key %s): %s, and %w, so a build's reads become its key",
			inputs.Name,
			nameKey[:12],
			looked.why,
			ErrorUntraced,
		)
	}
	// Untraced, as every machine but Workshop's tree builder builds: for this machine alone, keyed by the declared
	// Files and never found by a read set.
	var key string
	var keyError error
	keying(func() { key, keyError = Key(root, inputs) })
	if keyError != nil {
		return "", "", keyError
	}
	product, built, filledError := filled(filepath.Join(cache, "local", key), described, relocatingBuild)
	if filledError != nil {
		return "", "", filledError
	}
	outcome := "hit"
	if built {
		outcome = "miss"
	}
	// Another process finds this product by its name key alone, through the inputs that key it here.
	if pointLocalError := pointLocal(cache, nameKey, inputs); pointLocalError != nil {
		note("local name %s %s: %v", inputs.Name, nameKey[:12], pointLocalError)
	}
	return holding(nameKey, product), record(inputs.Name, key, outcome, started), nil
}

// findOnly is get under ADAMIC_BUILD_CACHE=find: the product is looked up where get looks for it on an untraced
// machine, by the cache's read sets and then where it would have been built for this machine alone, keyed by its
// declared Files on this tree, and never built, fetched from the store, audited, pointed to or recorded again. Nothing
// is made, not even the output directory. A miss is ErrorNotFound, with what moved since the product built under this
// name key here: one declared other files, the same files hold other content on this tree, a traced product's read
// sets value otherwise (their own why), or no product was (its name, a flag or a tool moved, or it never built).
func findOnly(root string, inputs Inputs, nameKey string, started time.Time) (string, string, error) {
	cache, outputLocationError := outputLocation()
	if outputLocationError != nil {
		return "", "", outputLocationError
	}
	var looked found
	var productForError error
	keying(func() { looked, productForError = productFor(root, cache, nameKey, 0, nil) })
	if productForError != nil {
		return "", "", productForError
	}
	if looked.directory != "" {
		return holding(nameKey, looked.directory), findHit(inputs.Name, nameKey, looked.key, started), nil
	}
	var key string
	var keyError error
	keying(func() { key, keyError = Key(root, inputs) })
	if keyError != nil {
		return "", "", keyError
	}
	if product, ok := existingPlace(filepath.Join(cache, "local", key)); ok {
		return holding(nameKey, product), findHit(inputs.Name, nameKey, key, started), nil
	}
	moved := "no product here was built under this name key, so its name, a flag or a tool moved, or it never built"
	prior, pointed := localInputs(cache, nameKey)
	added, dropped := filesMoved(prior.Files, inputs.Files)
	switch {
	case pointed && len(added)+len(dropped) > 0:
		moved = fmt.Sprintf(
			"the product built under this name key declared other files (added %s; dropped %s)",
			namedFiles(added),
			namedFiles(dropped),
		)
	case pointed:
		moved = "it declares the files the product built under this name key declared, and their content on this tree keys it elsewhere"
	case looked.why != "" && looked.why != noReadSets:
		// A traced product's read sets say what moved, as its own lookup does.
		moved = "its read sets: " + looked.why
	}
	return "", record(inputs.Name, key, "missing", started), fmt.Errorf(
		"%sproduct %s (name key %s, key %s) is %w: %s",
		location.FindMissingMarker,
		inputs.Name,
		nameKey[:12],
		key[:12],
		ErrorNotFound,
		moved,
	)
}

// findHit is a find mode hit's line, location.FindHitMarker and the product's name, name key and key, which Product
// logs; the census line goes to $ADAMIC_BUILD_LOG as every hit's does (record).
func findHit(name, nameKey, key string, started time.Time) string {
	record(name, key, "hit", started)
	return fmt.Sprintf(
		"%sproduct %s (name key %s, key %s)",
		location.FindHitMarker,
		name,
		nameKey[:12],
		key[:min(12, len(key))],
	)
}

// filesMoved is the files now declares that before didn't, and the ones before declared that now doesn't, each sorted.
func filesMoved(before, now []string) ([]string, []string) {
	var added []string
	var dropped []string
	for _, name := range now {
		if !slices.Contains(before, name) {
			added = append(added, name)
		}
	}
	for _, name := range before {
		if !slices.Contains(now, name) {
			dropped = append(dropped, name)
		}
	}
	slices.Sort(added)
	slices.Sort(dropped)
	return added, dropped
}

// namedFiles is up to 8 files, comma separated, with how many more there are, or none.
func namedFiles(files []string) string {
	if len(files) == 0 {
		return "none"
	}
	if len(files) > 8 {
		return fmt.Sprintf("%s, and %d more", strings.Join(files[:8], ", "), len(files)-8)
	}
	return strings.Join(files, ", ")
}

// tracedBuild builds into directory between markers naming the build, and returns its name key and id.
func tracedBuild(
	root string,
	inputs Inputs,
	directory string,
	build func(directory string) error,
) (string, string, error) {
	var nameKey string
	keying(func() { nameKey = NameKey(root, inputs) })
	id, tracedError := traced(nameKey, func() error { return build(directory) })
	return nameKey, id, tracedError
}

// journalBuilt journals a traced build where its product now is, for Settle to key and place, and whether it is lean.
func journalBuilt(root string, inputs Inputs, nameKey, id, directory string, lean *leanBuild) {
	entry := journalEntry{
		Event:     "built",
		Build:     id,
		NameKey:   nameKey,
		Directory: directory,
		Declared:  inputs.Files,
		Root:      root,
		Lean:      lean != nil,
		Modules:   inputs.Modules,
	}
	if lean != nil {
		entry.LeanCaller = lean.caller
		if lean.handed != nil {
			entry.Handed, entry.Temporary = lean.handed, filepath.Clean(os.TempDir())
		}
	}
	keying(func() { entry.Name, entry.Inputs = portable(root, inputs.Name), describe(root, inputs) })
	journal(entry)
}

// filled makes target by fill when it isn't there: into a private directory beside it, then whole by rename, so a
// product on disk is always complete and a failed fill leaves nothing; one filler per target across every process on
// the machine, the rest waiting to find it filled. target is its place where this process writes (location.Output),
// and a product already at the same place in the output directory or the build cache is the product, looked for
// before anything is made or locked, so a hit in a build cache this process only reads writes nothing there. It returns
// where the product is, and whether this call filled it.
func filled(target, inputs string, fill func(scratch string) error) (string, bool, error) {
	if placed, ok := existingPlace(target); ok {
		return placed, false, nil
	}
	if createDirectoryError := os.MkdirAll(filepath.Dir(target), 0o755); createDirectoryError != nil {
		return "", false, createDirectoryError
	}
	unlock, lockTargetError := lockTarget(target)
	if lockTargetError != nil {
		return "", false, lockTargetError
	}
	defer unlock()
	if placed, ok := existingPlace(target); ok {
		return placed, false, nil
	}
	name := filepath.Base(target)
	scratch, temporaryDirectoryError := os.MkdirTemp(filepath.Dir(target), ".building-"+name[:min(12, len(name))]+"-")
	if temporaryDirectoryError != nil {
		return "", false, temporaryDirectoryError
	}
	// abandoned is failure once the scratch directory is removed, with the removal's own error when it fails too.
	abandoned := func(failure error) error {
		if removeError := os.RemoveAll(scratch); removeError != nil {
			return errors.Join(failure, removeError)
		}
		return failure
	}
	if fillError := fill(scratch); fillError != nil {
		return "", false, abandoned(fillError)
	}
	if writeError := os.WriteFile(target+".inputs", []byte(inputs), 0o644); writeError != nil {
		return "", false, abandoned(writeError)
	}
	if renameError := os.Rename(scratch, target); renameError != nil {
		abandonedError := abandoned(renameError)
		// A product another placer put there whole is the product: found, not a failure (#bcae1e2).
		if placed, ok := existingPlace(target); ok {
			return placed, false, nil
		}
		return "", false, abandonedError
	}
	return target, true, nil
}

// lockTarget takes target's lock, which every process that places a product at target holds from its look to its
// rename: filled while it fills, and Settle while it places a settled build (placeSettled). Without it, a fetch and a
// settlement of one key each saw it missing, and the one whose rename lost failed its test with "file exists" while the
// product sat there (#bcae1e2). It returns the release.
func lockTarget(target string) (func(), error) {
	lock, openError := os.OpenFile(target+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if openError != nil {
		return nil, openError
	}
	if flockError := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); flockError != nil {
		if closeError := lock.Close(); closeError != nil {
			return nil, errors.Join(flockError, closeError)
		}
		return nil, flockError
	}
	return func() {
		// Ignored: the close below releases the lock with its descriptor, so an unlock that fails is released there.
		syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
		// Ignored: the lock file is never written, so a close that fails loses nothing, and the kernel frees the
		// descriptor, its lock with it, even when close reports an error.
		lock.Close()
	}, nil
}

// keyVersion is how build_cache builds and holds what Key addresses, the one input no product declares: a change to
// what a product's bytes hold for the same inputs moves it, so no key names two products. v2 is relocating's: a product
// names itself and every other product by name key (relative.go), so the same inputs made other bytes than v1's
// (Workshop, 02:50Z Oct 11: seven products a v1 tree published under one key, landable-6 built again, different). v3 is
// unstamped: Loom's unit environment builds with -buildvcs=false since 05:01Z Oct 11, and a hand-rolled product (a go
// build, a c-archive) keys the flags it declares, never `GOFLAGS`, so its v2 keys still named the stamped bytes trees
// had published before (landable-9b: 54 refs/action conflicts, each against a ref written at 04:14Z). v4 is placeless:
// a native product's debug info no longer names the random directory it was built in (native.Build and the runtime map
// it, #tsn1wp8), so its bytes are the same build to build, and differ from every v3 product that named its directory
// (landable-11: lint-profile-profiled and yaml-scalars-native, against refs landable-10 wrote). v5 is git's: a declared
// file is valued as a read set values it, by its git blob id and exec bit, a clean tracked file by the id git's index
// holds without reading it (#r47fdtt: a full hit of css_strings' Setup spent 15 to 19 s hashing declared trees, all of
// cohere 5.7 s, in every process that keyed it). A product's bytes are v4's, but every declared key moves, so each
// misses once, under a version that says why. v6 is modular: every declared Go key moves to its modules, each by its
// entry in the tree's go.mod and sum files (Inputs.Modules, #xywf356), in place of go.mod and go.sum whole, so a bump
// of a module a product doesn't reach no longer moves it; its bytes are v5's, and each misses once.
const keyVersion = "v6"

// Key is the product's address: a hash of every input, each length-prefixed so no two inputs run together.
func Key(root string, inputs Inputs) (string, error) {
	return keyAt(keyVersion, root, inputs)
}

// keyAt is Key under the given version, so a test can key the same inputs under an older one.
func keyAt(version, root string, inputs Inputs) (string, error) {
	hash := sha256.New()
	field := func(kind, value string) {
		fmt.Fprintf(hash, "%s %d\n%s\n", kind, len(value), value)
	}
	field("buildcache", version)
	field("name", portable(root, inputs.Name))
	for _, name := range inputs.Files {
		if hashPathError := hashPath(hash, root, name, field); hashPathError != nil {
			return "", hashPathError
		}
	}
	// The modules the build reaches, each by its entry on this tree, in place of go.mod and go.sum whole (#xywf356), or
	// where the entries can't stand for what go builds with, the graph's files whole, as a go request falls back.
	if inputs.Modules != nil {
		if hashModulesError := hashModules(hash, root, inputs, field); hashModulesError != nil {
			return "", hashModulesError
		}
	}
	for _, flag := range inputs.Flags {
		field("flag", portable(root, flag))
	}
	for _, tool := range inputs.Toolchain {
		field("tool", portable(root, tool))
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// hashModules is keyAt's part for inputs' modules: each module's entry and the graph's, or, where those can't be valued
// (a file of the graph git doesn't track, a selection go can't say), every file of the graph whole, as go reads it,
// said once in the build log as a go request's fallback is (sayKeyedWhole). A graph that can't be read at all, no
// go.work or a member outside the tree, is an error, as a declared file that isn't there is.
func hashModules(hash io.Writer, root string, inputs Inputs, field func(kind, value string)) error {
	entries, moduleEntriesError := moduleEntries(root, *inputs.Modules)
	if moduleEntriesError == nil {
		field(entries.Graph.Name, entries.Graph.Value)
		for _, entry := range entries.Modules {
			field(entry.Name, entry.Value)
		}
		return nil
	}
	files, filesError := module_graph.Files(diskFiles(root), inputs.Modules.Work, inputs.Modules.Module)
	if filesError != nil {
		return errors.Join(moduleEntriesError, filesError)
	}
	sayKeyedWhole(inputs.Name, moduleEntriesError.Error())
	for _, name := range files {
		_, statError := os.Lstat(filepath.Join(root, filepath.FromSlash(name)))
		switch {
		case errors.Is(statError, fs.ErrNotExist):
			field("module graph file absent", name)
		case statError != nil:
			return statError
		default:
			if hashPathError := hashPath(hash, root, name, field); hashPathError != nil {
				return hashPathError
			}
		}
	}
	return nil
}

// portable is a name, a flag or a tool report as every machine holding the same tree spells it, so a product Workshop
// built is the key a runner asks for (#t37sw0f: runners missed every product because keys named Workshop's machine).
// The repository's absolute path becomes <repository>, the tools root <tools> and the home directory ~, wherever one
// appears as a whole path, so a value keeps what it names inside the tree and loses where the tree was checked out and
// whose home it was built under (#zxq3k08: a unit whose home moved spelled its sysroot flag absolute, where ahra's
// spelled it ~). Go's parallel share (-p=N, or -p N, which Workshop's `GOFLAGS` carries as the core count it computed)
// is dropped: it changes how many packages build at once, never what they build. Everything else stays verbatim, so a
// flag that changes the output still changes the key.
func portable(root, value string) string {
	spelled := value
	for _, place := range places(root) {
		spelled = replacePath(spelled, place.path, place.name)
	}
	return withoutParallelShare(spelled)
}

// places are the directories portable rewrites, longest first, so a checkout inside the home directory becomes
// <repository> rather than ~/....: the repository, the build cache (a key that names another product by its path,
// such as estree's main=<build cache>/<key>/main.ts, names it by its key), the tools root (toolsPlaces), the home
// directory, and each as its symbolic links resolve (macOS spells /tmp as /private/tmp). A product this process holds
// anywhere else is <build cache>/<name
// key> too, as Relative names it: one built outside the cache (uncached, or its scratch directory while it builds), and
// the copy Resolved made of one, whose name holds a hash of this machine's roots (#sgemgmn: estree's misc port, keyed
// by its resolved main.ts, missed on every checkout but the one that built it).
func places(root string) []place {
	var found []place
	seen := map[string]bool{}
	add := func(path, name string, resolution func(string) string) {
		if !filepath.IsAbs(path) || filepath.Clean(path) == string(filepath.Separator) {
			return
		}
		for _, candidate := range []string{filepath.Clean(path), resolution(path)} {
			if candidate != "" && !seen[candidate] {
				seen[candidate] = true
				found = append(found, place{candidate, name})
			}
		}
	}
	if root != "" {
		add(root, "<repository>", resolvedOnce)
	}
	cache, cacheError := cacheLocation()
	if cacheError == nil {
		add(cache, "<build cache>", resolvedOnce)
	}
	// The output directory is <build cache> too: Loom copies what this process writes there into the cache, so a key
	// that names a product by its path names it alike from either.
	if output, outputLocationError := outputLocation(); outputLocationError == nil &&
		(cacheError != nil || output != cache) {
		add(output, "<build cache>", resolvedOnce)
	}
	home, homeError := os.UserHomeDir()
	for _, tools := range toolsPlaces(home) {
		add(tools, "<tools>", resolvedOnce)
	}
	if homeError == nil {
		add(home, "~", resolvedOnce)
	}
	for _, products := range []*sync.Map{&productDirectories, &resolvedCopies} {
		products.Range(func(directory, key any) bool {
			held, isString := directory.(string)
			nameKey, isNameKey := key.(string)
			if !isString || !isNameKey {
				// Invariant: located and Resolved are these maps' only writers, and each stores a directory's path
				// under its name key.
				panic(fmt.Sprintf("a product map holds %T under %T", key, directory))
			}
			add(held, "<build cache>/"+nameKey, productResolved)
			return true
		})
	}
	sort.SliceStable(found, func(left, right int) bool { return len(found[left].path) > len(found[right].path) })
	return found
}

// toolsPlacesFound holds toolsPlaces' answer by ADAMIC_TOOLS and the home it was read under.
var toolsPlacesFound sync.Map

// toolsPlaces are the spellings of the tools root portable writes as <tools> (#zxq3k08, Node's ruling): ADAMIC_TOOLS,
// the root Loom hands every product test and unit, and each place a toolchain is looked for in (Loom's
// launch.AdamicToolsPlaces: home's adamic-tools and .adamic-tools) that resolves to the same directory, since on the
// house's boxes ~/.adamic-tools is a link to ~/adamic-tools and a flag can spell either. Never /opt/adamic-tools, the
// last of Loom's places: under a trace a stat of it is a read of a path outside the home and the tree, keyed absolute
// by whether it's there (classifyPath), so it would move every key that keys a place and split them on a box whose /opt
// differs (the scoped pair on Golem, Oct 25: 7 read sets gained /opt and /opt/adamic-tools); a box whose root is
// there names it in ADAMIC_TOOLS itself. The
// two beside ADAMIC_TOOLS's own directory are asked too, whatever this process's home: a unit whose home moved still
// reads a flag env.sh spelled under the box user's (#y4kty3d's /home/ahra/.adamic-tools/...). Longest
// first, ahead of ~, as places sorts them, so a tool under the home is <tools> under every home. With ADAMIC_TOOLS
// unset, or naming nowhere that resolves, there are none, and a tool under the home is ~ as before. Each answer is kept
// by the two values it read (toolsPlacesFound), a candidate that isn't there included: places runs for every name, flag
// and tool of every key, and a place resolved again on each would be a stat per call under the trace.
func toolsPlaces(home string) []string {
	tools := os.Getenv("ADAMIC_TOOLS")
	if tools == "" {
		return nil
	}
	if found, ok := toolsPlacesFound.Load(tools + "\x00" + home); ok {
		kept, isPlaces := found.([]string)
		if !isPlaces {
			// Invariant: toolsPlaces is toolsPlacesFound's only writer, and it stores the places it found.
			panic(fmt.Sprintf("toolsPlacesFound holds %T for %s", found, tools))
		}
		return kept
	}
	found := toolsPlacesOf(tools, home)
	toolsPlacesFound.Store(tools+"\x00"+home, found)
	return found
}

// toolsPlacesOf is toolsPlaces for tools, ADAMIC_TOOLS's value, under home.
func toolsPlacesOf(tools, home string) []string {
	root := resolved(tools)
	if root == "" {
		return nil
	}
	found := []string{tools}
	for _, candidate := range []string{
		filepath.Join(filepath.Dir(tools), "adamic-tools"),
		filepath.Join(filepath.Dir(tools), ".adamic-tools"),
		filepath.Join(home, "adamic-tools"),
		filepath.Join(home, ".adamic-tools"),
	} {
		if !slices.Contains(found, candidate) && filepath.IsAbs(candidate) && resolved(candidate) == root {
			found = append(found, candidate)
		}
	}
	return found
}

// rootResolutions and directoryResolutions hold what each directory places has met resolves to: the repository, the
// build cache, the output directory and the home directory in the first, each product directory in the second, two
// maps so a product directory's kept failure can never stand for a root of the same path (Tests' should on
// cb285d2e33). places runs for every name, flag and tool of every key a
// process computes, and a resolution is a stat per path element, each one a stop under a trace and a record in the BPF
// tracer's ring (home-6's dry run, Oct 11: go/compiler/bridge/typescript_go's BridgeInputProofs spent its whole 10
// minutes resolving product directories for the keys it checks; Cloud, Oct 17: one of typescript_printer's NPM tests
// lstat'ed /home and the home directory 32,600 times each, 94% of its 127,613 stats repeats, and Adam's ring
// overflowed). Each resolves once, keyed by its path as given, so a variable that names another directory resolves that
// one; sync.Map makes the memo safe for the keys a process computes at once. A symlink retargeted mid-process can't
// matter: these are the process's own roots, the repository and home before it starts and the cache and output from its
// environment, set before it keys anything, and a product directory stays where the process located it.
var rootResolutions, directoryResolutions sync.Map

// resolvedOnce is one of the process's own roots resolved, kept only when it worked: a root resolved before it exists
// (an output or a cache made later) resolves again until it does, so a key never loses its resolved spelling for the
// rest of the process (Tests' M1 and Node's must on 34635b121a).
func resolvedOnce(directory string) string {
	if value, ok := rootResolutions.Load(directory); ok {
		held, isString := value.(string)
		if !isString {
			// Invariant: resolvedOnce is rootResolutions' only writer, and it stores a resolved path.
			panic(fmt.Sprintf("rootResolutions holds %T for %s", value, directory))
		}
		return held
	}
	value := resolved(directory)
	if value != "" {
		rootResolutions.Store(directory, value)
	}
	return value
}

// productResolved is a product directory resolved, kept whether or not it worked, as since Oct 11: a directory the
// process located exists while it's held, and one removed without being forgotten would otherwise cost a stat per path
// element again for every key.
func productResolved(directory string) string {
	if value, ok := directoryResolutions.Load(directory); ok {
		held, isString := value.(string)
		if !isString {
			// Invariant: productResolved is directoryResolutions' only writer, and it stores a resolved path.
			panic(fmt.Sprintf("directoryResolutions holds %T for %s", value, directory))
		}
		return held
	}
	value := resolved(directory)
	directoryResolutions.Store(directory, value)
	return value
}

// parallelShare is go's -p flag as a token of its own: after the start, a space, a quote or an equals sign
// (`GOFLAGS=-p=8`), and before the end, a space or a quote.
var parallelShare = regexp.MustCompile(`(^|[\s'"=])-p(?:=|[ \t]+)[0-9]+([\s'"]|$)`)

func withoutParallelShare(value string) string {
	remaining := value
	for {
		match := parallelShare.FindStringSubmatchIndex(remaining)
		if match == nil {
			return remaining
		}
		left, right := remaining[match[2]:match[3]], remaining[match[4]:match[5]]
		// What bounded the token survives, once: "a -p=8 b" is "a b", "a -p=8" is "a", "GOFLAGS=-p=8 -trimpath" is
		// "GOFLAGS=-trimpath", "'-p=8'" is "''". A quote or an equals sign is kept; two spaces become one.
		leftMark, rightMark := strings.TrimSpace(left) != "", strings.TrimSpace(right) != ""
		keep := ""
		switch {
		case leftMark && rightMark:
			keep = left + right
		case leftMark:
			keep = left
		case rightMark:
			keep = right
		case left != "" && right != "":
			keep = left
		}
		remaining = remaining[:match[0]] + keep + remaining[match[1]:]
	}
}

// declaredFile refuses a declared File that names no path of the repository by its root-relative name: an absolute
// path, or one that leaves the root.
func declaredFile(name string) error {
	if filepath.IsAbs(name) || strings.HasPrefix(filepath.Clean(name), "..") {
		return fmt.Errorf("input %q must be inside the repository, relative to its root", name)
	}
	return nil
}

func hashPath(hash io.Writer, root, name string, field func(kind, value string)) error {
	if declaredFileError := declaredFile(name); declaredFileError != nil {
		return declaredFileError
	}
	start := filepath.Join(root, name)
	// A declared path's entries are gathered first and valued after, so its files are asked of git at once (askDirty),
	// then fielded in the walk's order.
	type walked struct {
		kind, relative, path, target string
		info                         fs.FileInfo
	}
	entries := []walked{}
	files := []string{}
	// WalkDir visits in lexical order, so the same tree always hashes the same.
	walkError := filepath.WalkDir(start, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativePathError := filepath.Rel(root, path)
		if relativePathError != nil {
			return relativePathError
		}
		relative = filepath.ToSlash(relative)
		// Git's own record is never an input: a .git directory, or a submodule's .git file, whose content is the path
		// of its git directory (gitdir: /home/ahra/...), so a checkout, a worktree and an unpacked source of one tree
		// key the same (#smkk3et).
		if entry.Name() == ".git" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if unkeyed(relative) {
			return nil
		}
		// Under a named directory, only what the tree carries: a checkout's untracked files (a build's leftovers, a
		// stray note) are not in the source a runner unpacks, so they never key a product. A path named in Files is
		// hashed whether or not git tracks it.
		if path != start && !Tracked(root, path, entry.IsDir()) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, infoError := entry.Info()
		if infoError != nil {
			return infoError
		}
		switch {
		case entry.IsDir():
			entries = append(entries, walked{kind: "directory", relative: relative})
		case info.Mode()&fs.ModeSymlink != 0:
			target, readLinkError := os.Readlink(path)
			if readLinkError != nil {
				return readLinkError
			}
			entries = append(entries, walked{kind: "symlink", relative: relative, target: target})
		case info.Mode().IsRegular():
			entries = append(entries, walked{kind: "file", relative: relative, path: path, info: info})
			files = append(files, path)
		default:
			return fmt.Errorf("input %s is neither a file, a directory nor a symlink", relative)
		}
		return nil
	})
	if walkError != nil {
		return walkError
	}
	askDirty(root, files)
	for _, each := range entries {
		switch each.kind {
		case "directory":
			field("directory", each.relative)
		case "symlink":
			field("symlink", each.relative+" -> "+each.target)
		default:
			// As a read set values it: a clean tracked file by the id git's index holds, unread, anything else hashed
			// as git hashes a blob, so a checkout and an unpacked source key the same.
			value, gitValueError := gitValue(root, each.path, each.info)
			if gitValueError != nil {
				return gitValueError
			}
			field("file", each.relative+" "+value)
		}
	}
	return nil
}

// unkeyed is a file no key reads even when named: go.work.sum, go's record of the checksums of modules the workspace
// fetched, which go writes as a run needs one (Workshop's proof, Oct 10: a checkout gained one mid-run and every key
// naming it moved) and which changes no build's output, since go.mod and go.work pin what it verifies.
func unkeyed(name string) bool {
	return path.Base(name) == "go.work.sum"
}

// trackedFiles is what git tracks in one repository: each tracked path (a file, a symbolic link, or a submodule's
// gitlink), relative to it, and every directory holding one. all is set when git couldn't say, and then everything
// counts, as in a tree with no git at all.
type trackedFiles struct {
	paths, directories map[string]bool
	all                bool
	// objects are git's ids of the files the index (or an unpacked source's manifest) holds, by path, with their modes;
	// dirty are those whose working copy differs from the index, so a read set values a clean file by its id without
	// reading it. taken is when git listed the index, or when the manifest's listing was written.
	objects map[string]gitObject
	dirty   map[string]bool
	taken   time.Time
	// checkout is the repository's directory when git listed it, "" for a manifest's listing, which has no working copy
	// to compare. Its dirty files are asked of git path by path as a key values them (askDirty), never of the whole
	// tree at once: a repository-wide diff-files stats every tracked file, and a test that values ten files would read,
	// to a trace of it, as having looked up every file the tree tracks (Keys' condition 1 on #0g4eykb). asked are the
	// paths git has answered for, under mutex, which guards dirty too.
	checkout string
	mutex    sync.Mutex
	asked    map[string]bool
}

// diffFilesBatch is how many paths one diff-files is asked of, so a key valuing thousands of files asks git a few
// times, never once a file, and never past the system's bound on a command's arguments.
const diffFilesBatch = 1000

// dirtyOf says whether relative, a file the index holds, differs from it: git is asked of it alone when no batch has
// asked of it (askDirty), so an answer never goes unasked.
func (files *trackedFiles) dirtyOf(relative string) bool {
	files.mutex.Lock()
	defer files.mutex.Unlock()
	files.askLocked([]string{relative})
	return files.dirty[relative]
}

// askLocked asks git which of relatives, files the index holds, differ from it, those git hasn't answered for yet, each
// by a literal pathspec, so a name holding a space or a glob character names itself alone. diff-files asks no submodule
// whether it is dirty (--ignore-submodules): without it git runs status in every submodule, and that recurses, so a
// checkout's root, cohere and cohere's TypeScript submodule each swept that submodule's index (#npd568j); a gitlink is
// never asked, being no file, and a file inside a submodule is the nearest repository's own to answer. Git reads .git,
// which no product's read set may hold, so asking is keying, and it runs with toolchain's git environment, so nothing
// of the home (a ~/.gitconfig's filter, fsmonitor or autocrlf) shapes the answer. A question git can't answer marks
// its paths dirty, so they're hashed, as a file git never answered for is, and a value never rests on an answer git
// didn't give. The caller holds files' mutex.
func (files *trackedFiles) askLocked(relatives []string) {
	if files.checkout == "" {
		return
	}
	pending := []string{}
	for _, relative := range relatives {
		if !files.asked[relative] {
			files.asked[relative] = true
			pending = append(pending, relative)
		}
	}
	for start := 0; start < len(pending); start += diffFilesBatch {
		batch := pending[start:min(start+diffFilesBatch, len(pending))]
		var dirty []byte
		var gitError error
		keying(func() {
			dirty, gitError = toolchain.GitCommand(append([]string{
				"--literal-pathspecs",
				"-C",
				files.checkout,
				"diff-files",
				"--ignore-submodules",
				"--name-only",
				"-z",
				"--",
			}, batch...)...).Output()
		})
		if gitError != nil {
			for _, relative := range batch {
				files.dirty[relative] = true
			}
			continue
		}
		for _, name := range strings.Split(string(dirty), "\x00") {
			if name != "" {
				files.dirty[name] = true
			}
		}
	}
}

// askDirty asks, in as few of git's runs as it can, whether each of names, files under root, differs from the index of
// the nearest repository above it, before a key values them: a key valuing many files asks git of those files alone.
// A name no repository's index holds as a file has nothing to ask.
func askDirty(root string, names []string) {
	byRepository := map[*trackedFiles][]string{}
	for _, name := range names {
		for at := filepath.Dir(name); inside(root, at) || at == root; at = filepath.Dir(at) {
			files := repositoryAt(at)
			if files == nil {
				if at == root {
					break
				}
				continue
			}
			relative, relativePathError := filepath.Rel(at, name)
			if relativePathError != nil || files.all {
				break
			}
			relative = filepath.ToSlash(relative)
			if object, held := files.objects[relative]; held && strings.HasPrefix(object.mode, "100") {
				byRepository[files] = append(byRepository[files], relative)
			}
			break
		}
	}
	for files, relatives := range byRepository {
		files.mutex.Lock()
		files.askLocked(relatives)
		files.mutex.Unlock()
	}
}

type gitObject struct{ mode, id string }

// repositories holds each directory's trackedFiles once per process, or nil for a directory that isn't a repository's.
var repositories sync.Map

// Tracked says whether name, under root, is in the source the tree carries: an entry of the nearest repository above
// it at or under root (git ls-files there, so a submodule answers for its own files), or anything at all when there is
// none, as in an unpacked source. Key asks it of everything under a directory it hashes; a test that lists a tree's
// files itself into Files asks it too, so a checkout's leftovers never key a product (#smkk3et).
func Tracked(root, name string, directory bool) bool {
	for at := filepath.Dir(name); inside(root, at) || at == root; at = filepath.Dir(at) {
		files := repositoryAt(at)
		if files == nil {
			if at == root {
				break
			}
			continue
		}
		if files.all {
			return true
		}
		relative, relativePathError := filepath.Rel(at, name)
		if relativePathError != nil {
			return true
		}
		relative = filepath.ToSlash(relative)
		// Inside a submodule whose files are there without its git directory (product_identity -elsewhere links
		// cohere's in), the repository above knows the submodule only as a gitlink, so everything under it counts.
		for parent := path.Dir(relative); parent != "."; parent = path.Dir(parent) {
			if files.paths[parent] {
				return true
			}
		}
		return files.paths[relative] || directory && files.directories[relative]
	}
	return true
}

// statGit is os.Lstat, of a directory's .git: a test watches it.
var statGit = os.Lstat

func repositoryAt(directory string) *trackedFiles {
	if found, ok := repositories.Load(directory); ok {
		return heldRepository(found, directory)
	}
	var files *trackedFiles
	// Whether directory holds .git is a look at .git, which no product's read set may hold, so it is keying, as the
	// listing is: a build that asks Tracked of a directory never reads .git (#1p6sent, a traced walk of the tree).
	repository := false
	keying(func() {
		_, statGitError := statGit(filepath.Join(directory, ".git"))
		repository = statGitError == nil
	})
	if repository {
		files = &trackedFiles{
			paths:       map[string]bool{},
			directories: map[string]bool{},
			objects:     map[string]gitObject{},
			dirty:       map[string]bool{},
			taken:       time.Now(),
			checkout:    directory,
			asked:       map[string]bool{},
		}
		var listed []byte
		var gitError error
		// git reads .git, which no product's read set may hold: listing what the tree carries is keying. It runs with
		// toolchain's git environment, so nothing of the home (a ~/.gitconfig's filter, fsmonitor or autocrlf) shapes
		// what it says the tree holds. Which files differ from the index is asked as a key values them (askLocked),
		// never here, since listing the index stats no file.
		keying(func() {
			listed, gitError = toolchain.GitCommand("-C", directory, "ls-files", "-s", "-v", "-z").Output()
		})
		if gitError != nil {
			files.all = true
		}
		for _, line := range strings.Split(string(listed), "\x00") {
			// <tag> <mode> <id> <stage>\t<path>: a tag other than H (assume-unchanged in lower case, S for
			// skip-worktree) is a file git stops comparing with its index, so its id may be stale and it is hashed.
			fields, name, ok := strings.Cut(line, "\t")
			if !ok || name == "" {
				continue
			}
			if parts := strings.Fields(fields); len(parts) == 4 {
				files.objects[name] = gitObject{mode: parts[1], id: parts[2]}
				if parts[0] != "H" {
					files.dirty[name] = true
				}
			}
			files.paths[name] = true
			for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
				files.directories[parent] = true
			}
		}
	} else if listing, taken, ok := keyedManifestListing(directory); ok {
		// A Loom runner's source has no .git: build-tree ships git's answers for each repository in a manifest, so the
		// tracked files are its listing and nothing else, never the npm packages or the manifest the source carries
		// beside them (#59paqn3). A file is valued by the blob id the listing holds for it, unread, as a checkout's
		// clean file is by its index's, when it was last modified a second before the listing was written: the source
		// was unpacked from the commit the listing names (Loom checks every file against it before it ships one), so
		// only a change since, which moves the file's time past the listing's, can make the two differ, and such a file
		// is hashed (#szswjtc: a runner's lookup read and hashed every file of a product's read set, 8 to 27 s a hit).
		// Either way a file's value is its git blob id, so the key is a checkout's.
		files = &trackedFiles{
			paths:       map[string]bool{},
			directories: map[string]bool{},
			objects:     map[string]gitObject{},
			dirty:       map[string]bool{},
			taken:       taken,
			asked:       map[string]bool{},
		}
		for _, line := range strings.Split(string(listing), "\x00") {
			// <mode> <type> <id>\t<path>, as git ls-tree -r -z --full-tree `HEAD` writes it. A submodule's entry (a
			// commit) names its repository's commit, not a file's content, so only a blob is a file's id.
			fields, name, ok := strings.Cut(line, "\t")
			if !ok || name == "" {
				continue
			}
			if parts := strings.Fields(fields); len(parts) == 3 && parts[1] == "blob" {
				files.objects[name] = gitObject{mode: parts[0], id: parts[2]}
			}
			files.paths[name] = true
			for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
				files.directories[parent] = true
			}
		}
	}
	found, _ := repositories.LoadOrStore(directory, files)
	return heldRepository(found, directory)
}

// heldRepository is what repositories holds for directory, as repositoryAt stored it.
func heldRepository(found any, directory string) *trackedFiles {
	files, isTrackedFiles := found.(*trackedFiles)
	if !isTrackedFiles {
		// Invariant: repositoryAt is repositories' only writer, and it stores a *trackedFiles, nil for a directory that
		// isn't a repository's, which is still of that type.
		panic(fmt.Sprintf("repositories holds %T for %s", found, directory))
	}
	return files
}

// trackedManifestDirectory is where a source with no .git carries git's answers about each of its repositories, at the
// source's root: the tree's own listing at .tracked/files, a submodule's at .tracked/<its path>/files (Loom's
// builder/tracked.go writes them, `git ls-tree -r -z --full-tree HEAD` byte for byte).
const trackedManifestDirectory = ".tracked"

// keyedManifestListing is manifestListing, run as keying: the manifest stands where .git would, so the probe for it at
// each parent and the read of its listing are keying, as statGit's look and git's listing are, and a traced product
// test from an unpacked source never records .tracked in its read set, where it is refused as untracked (#asrz3cy). A
// file the listing names is still the build's read when the build reads it.
func keyedManifestListing(directory string) (listing []byte, taken time.Time, ok bool) {
	keying(func() { listing, taken, ok = manifestListing(directory) })
	return listing, taken, ok
}

// statManifest and openManifest are os.Stat and os.Open, of a source's manifest: a test watches them.
var statManifest = os.Stat
var openManifest = os.Open

// manifestListing is directory's repository's listing from the manifest at or above it, and when it was written (its
// modification time), when the manifest records directory as a repository; a directory it doesn't record isn't one.
func manifestListing(directory string) ([]byte, time.Time, bool) {
	for root := directory; ; root = filepath.Dir(root) {
		if info, statManifestError := statManifest(
			filepath.Join(root, trackedManifestDirectory),
		); statManifestError == nil && info.IsDir() {
			relative, relativePathError := filepath.Rel(root, directory)
			if relativePathError != nil ||
				relative == trackedManifestDirectory ||
				strings.HasPrefix(relative, trackedManifestDirectory+string(filepath.Separator)) {
				return nil, time.Time{}, false
			}
			file, openManifestError := openManifest(filepath.Join(root, trackedManifestDirectory, relative, "files"))
			if openManifestError != nil {
				return nil, time.Time{}, false
			}
			// Ignored: the listing is opened only to read, and is read whole, or refused, before this returns.
			defer file.Close()
			info, statError := file.Stat()
			if statError != nil {
				return nil, time.Time{}, false
			}
			listing, readError := io.ReadAll(file)
			return listing, info.ModTime(), readError == nil
		}
		if filepath.Dir(root) == root {
			return nil, time.Time{}, false
		}
	}
}

var tools sync.Map

// Tool names a tool by its own report, such as Tool("clang", "--version"), running it once per process. A tool
// that can't run is named by its error, so the build that needs it fails rather than reusing another's product.
//
// The report names what the tool is, never where or how it was found, so one tool on two machines reports the same
// (#t37sw0f). It is the tool's standard output (its standard error only when it writes nothing else, as clang -v
// does), so a note on standard error, such as go's "go: downloading go1.27.1" the first time a machine meets the
// tree's release, never enters a key. The tool is labelled by its file name, not the path it was called by, and where
// it is installed reads as <name>: toolReport drops InstalledDir and installedAs rewrites the install prefix.
// Tool("go", "env", names...) reports each variable as goSetting keys it (gobuild.go): the release a `GOTOOLCHAIN`
// selects rather than the policy that selected it, the workspace's content rather than its path, and no locations.
//
// A bare name is the program toolchain.Path resolves it to (under ADAMIC_TOOLS first, as a box's PATH has it), the one
// a build asking toolchain runs, and it runs under toolchain.Environment, the environment that build runs its tools
// with: run under the caller's whole environment, the report could name another tool than the one that built (Tests,
// from Lint's review of Compiler's rows, Oct 12: native's clang --version; refusal_rewrite's go, whose `GOTOOLCHAIN` a
// go env file set for the key and `GOENV=off` took from the build).
func Tool(name string, arguments ...string) string {
	command := strings.Join(append([]string{name}, arguments...), " ")
	entry, _ := tools.LoadOrStore(command, &toolRun{})
	report, isToolRun := entry.(*toolRun)
	if !isToolRun {
		// Invariant: Tool is tools' only writer, and it stores a *toolRun.
		panic(fmt.Sprintf("tools holds %T for %s", entry, command))
	}
	// Parallel tests asking at once wait on the first one's run rather than each running the tool.
	report.once.Do(func() {
		label := strings.Join(append([]string{filepath.Base(name)}, arguments...), " ")
		keying(func() { report.value = toolValue(name, label, arguments, toolchain.Environment()) })
	})
	return report.value
}

// CompilerReport is a C compiler's report for a key, read under the triple the build compiles for: Tool(compiler,
// "--target=<triple>", "--version"). clang picks its config files by target (`<triple>-clang.cfg`, `<triple>.cfg`), so
// a bare --version reports only its default triple's, and a config that changes a cross build's compile would move no
// key (Node's must on #5xsd2ha). The triple is toolchain.Triple of the build's platform, toolchain.Platform of this
// process's environment, the one native_runtime.Flags names and cgo's compilers name (toolchain.Compilers). A build for
// another target than its platform's, a wasm32 one, reads Tool(compiler, "--target=<its triple>", "--version") itself.
func CompilerReport(compiler string) string {
	return Tool(compiler, compilerReportArguments(os.Environ())...)
}

// compilerReportArguments are CompilerReport's arguments for the build platform environment names: --version under its
// triple, or alone for a platform the table has no row for, where no native build is.
func compilerReportArguments(environment []string) []string {
	triple, tripleError := toolchain.Triple(toolchain.Platform(environment))
	if tripleError != nil {
		return []string{"--version"}
	}
	return []string{"--target=" + triple, "--version"}
}

// A tool busy as it is executed is asked again, up to toolBusyAttempts times toolBusyWait apart.
const (
	toolBusyAttempts = 50
	toolBusyWait     = 20 * time.Millisecond
)

// toolBusyPause is the pause between a busy tool's attempts, toolBusyWait. A test sets it to end the busy spell itself,
// so its retry waits on that event rather than on a writer's sleep that load can stretch past toolBusyAttempts' second.
var toolBusyPause = func() { time.Sleep(toolBusyWait) }

// A toolRun is one tool's report, run once however many tests ask for it at the same time.
type toolRun struct {
	once  sync.Once
	value string
}

// toolValue runs a tool for Tool: what it reads is the key's, never a build's. environment is the whole environment it
// runs with.
func toolValue(name, label string, arguments, environment []string) string {
	var value string
	if filepath.Base(name) == "go" && len(arguments) > 0 && arguments[0] == "env" {
		settings, _, goSettingsError := goSettings("", environment, arguments[1:])
		value = label + ": " + strings.Join(settings, "\n")
		if goSettingsError != nil {
			value += " (" + goSettingsError.Error() + ")"
		}
	} else {
		var output bytes.Buffer
		var diagnostics bytes.Buffer
		path, pathError := toolchain.Path(name)
		if pathError != nil {
			// As a run that couldn't start reports it: no output, then the error.
			return label + ":  (" + pathError.Error() + ")"
		}
		var runError error
		// A tool written a moment ago can be busy for a moment more (`ETXTBSY`): a process forked meanwhile, by a test
		// running beside this one, holds the writer's descriptor until it execs, and exec refuses a file open for
		// writing. That says nothing of the tool, so it is asked again rather than named by the error and its path
		// (landable-8, on Cloud: TestAToolsReportNamesTheToolNotItsPlace under a loaded unit).
		for attempt := 0; ; attempt++ {
			output.Reset()
			diagnostics.Reset()
			run := exec.Command(path, arguments...)
			run.Env = environment
			run.Stdout, run.Stderr = &output, &diagnostics
			if runError = run.Run(); !errors.Is(runError, syscall.ETXTBSY) || attempt == toolBusyAttempts {
				break
			}
			toolBusyPause()
		}
		report := output.String()
		if strings.TrimSpace(report) == "" {
			report = diagnostics.String()
		}
		// The report's config files are read by the paths it names, so they're keyed before the install prefix is
		// rewritten. A config that can't be read refuses the report: the tool is named by that error alone, as one that
		// can't run is, so no key reads as one whose configs it read.
		reported, refused := toolReport(report)
		if refused != nil {
			return label + ":  (" + refused.Error() + ")"
		}
		value = label + ": " + installedAs(path, reported)
		if runError != nil {
			value += " (" + runError.Error() + ")"
		}
	}
	return value
}

// toolReport is a tool's report without the lines that say only where it is installed: clang's --version ends
// with InstalledDir, which differs by home (/home/ahra, /home/cloud, /root on a Codex instance) for the same clang,
// and would key one product apart on every machine (Loom, Oct 9: a key that depends on the home directory is a
// reproducibility bug). Everything that names what the tool is (its version, target and thread model) stays. Each
// config file clang reports reading is keyed by what it holds and by the files it names, never by its path
// (toolchain.ConfigurationsByContent, Node's rule on #t3rw158), and a config it can't read is the report's error.
func toolReport(output string) (string, error) {
	configured, configurationsByContentError := toolchain.ConfigurationsByContent(strings.TrimSpace(output))
	if configurationsByContentError != nil {
		return "", configurationsByContentError
	}
	lines := []string{}
	for _, line := range strings.Split(configured, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "InstalledDir:") {
			continue
		}
		lines = append(lines, line)
	}
	return strings.TrimSpace(strings.Join(lines, "\n")), nil
}

// installedAs rewrites the tool's install prefix, the directory above the bin it runs from, to <name> in its report:
// clang -print-resource-dir says /opt/adamic-tools/llvm/lib/clang/20 on a cloud box and
// /home/ahra/adamic-tools/llvm/lib/clang/20 on Workshop for one clang, and both read <clang>/lib/clang/20. path is the
// program that ran, as toolchain.Path resolved it.
//
// The longer prefix is rewritten first. A runner runs $ADAMIC_TOOLS/bin/clang, a link to adamic-tools/llvm/bin/clang,
// and its prefix /home/ahra/adamic-tools is the start of the one clang reports, so rewriting it first left
// <clang>/llvm/bin where Workshop, running ~/.adamic-tools/bin/clang to the same clang, said <clang>/bin, and keyed
// every product that names clang apart (#94aa17s: type_aware's volume-type-symbol-native, 9c677aae81cf on Home and
// Cloud, 8b42c20f9b4a on Workshop).
func installedAs(path, report string) string {
	absolute, absolutePathError := filepath.Abs(path)
	if absolutePathError != nil {
		// A path that can't be made absolute names no install prefix, so the report stays as the tool wrote it.
		return report
	}
	prefixes := []string{}
	for _, executable := range []string{absolute, resolved(absolute)} {
		bin := filepath.Dir(executable)
		if executable == "" || filepath.Base(bin) != "bin" || filepath.Dir(bin) == string(filepath.Separator) {
			continue
		}
		prefixes = append(prefixes, filepath.Dir(bin))
	}
	sort.SliceStable(prefixes, func(left, right int) bool { return len(prefixes[left]) > len(prefixes[right]) })
	rewritten := report
	for _, prefix := range prefixes {
		rewritten = replacePath(rewritten, prefix, "<"+filepath.Base(absolute)+">")
	}
	return rewritten
}

// cacheDirectory is where this process writes products (outputLocation), made if it isn't there: the build cache, or
// the output directory ADAMIC_BUILD_OUTPUT_DIR names, never both, so a build cache this process only reads is never
// made or touched. Every lookup reads it first and the build cache after it (location.ReadPlaces).
func cacheDirectory() (string, error) {
	directory, outputLocationError := outputLocation()
	if outputLocationError != nil {
		return "", outputLocationError
	}
	return directory, os.MkdirAll(directory, 0o755)
}

// describe is a product's inputs as its key reads them (its name, each flag and tool portable), beside it in the cache,
// so the same product's two descriptions from two machines diff to the input that keyed them apart.
func describe(root string, inputs Inputs) string {
	lines := []string{"name " + portable(root, inputs.Name)}
	for _, name := range inputs.Files {
		if !unkeyed(name) {
			lines = append(lines, "file "+name)
		}
	}
	for _, flag := range inputs.Flags {
		lines = append(lines, "flag "+portable(root, flag))
	}
	for _, tool := range inputs.Toolchain {
		lines = append(lines, "tool "+portable(root, tool))
	}
	if inputs.Modules != nil {
		graph := "modules of module " + inputs.Modules.Module
		if inputs.Modules.Work {
			graph = "modules of work"
		}
		lines = append(lines, graph)
		for _, each := range inputs.Modules.Closure {
			line := "module " + each.Path + " " + each.Version
			if each.Main {
				line += " main"
			}
			if each.Replace != nil {
				line += " => " + strings.TrimSpace(each.Replace.Path+" "+each.Replace.Version)
			}
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

// note appends a line about the store to $ADAMIC_BUILD_LOG when set, beside the census lines.
func note(format string, arguments ...any) {
	if path := os.Getenv("ADAMIC_BUILD_LOG"); path != "" {
		if file, openError := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); openError == nil {
			// Ignored: a note is for a reader of the log, and no build's outcome rests on it.
			fmt.Fprintf(file, format+"\n", arguments...)
			// Ignored: a close that fails loses at most this note, which no build's outcome rests on.
			file.Close()
		}
	}
}

// record is the product's census line, 'build <name> <key12> hit|fetched|audited|miss|missing|off <seconds>', also
// appended to $ADAMIC_BUILD_LOG when set, so the gate can count every build as its own unit. missing is read mode's
// miss, which built nothing.
func record(name, key, outcome string, started time.Time) string {
	line := fmt.Sprintf(
		"build %s %s %s %.2f",
		strings.ReplaceAll(name, " ", "_"),
		key[:min(12, len(key))],
		outcome,
		time.Since(started).Seconds(),
	)
	if path := os.Getenv("ADAMIC_BUILD_LOG"); path != "" {
		if file, openError := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); openError == nil {
			// Ignored: the log is a copy of the census line, which record returns to its caller whatever the log takes.
			file.WriteString(line + "\n")
			// Ignored: a close that fails loses at most this copy of the line, which the caller already holds.
			file.Close()
		}
	}
	return line
}
