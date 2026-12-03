package native

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/system-inc/adamic/internal/native_runtime"
)

// A program's main.c is keyed by what its compile reads, read just before clang compiles it (#2r9xhqs, the C bytes
// object cache): clang's build as a split unit's key reads it (unitClang), the environment clang reads, every argument
// of the compile with each per-build place written as a placeholder, every file the preprocessing read by its bytes,
// and main.c preprocessed, which holds what resolution decided of every header it reached. An object the cache holds
// under the key is copied to main.o and nothing compiles. A miss compiles, and after the compile the preprocessing runs
// again and every file it read is looked at again (objectKeying.recheck), so a header changed while main.c compiled is
// caught and its object is never stored.
//
// Preprocessed bytes keep the column of a line's first token but no other spacing and no comment, and a Debug or
// sanitized object's line table records each token's column: two sources a space apart inside a line preprocess to the
// same bytes and compile, under -g, to other objects (Golem, clang 20.1.8). So every file the preprocessing read is
// keyed by its own bytes too, which hold every column.

// objectTrustVariable is how far a build's objects are trusted, read once a process: main, a build of main's own, reads
// and writes the main directory alone; candidate reads main's, then its own, and writes its own alone, so nothing a
// candidate compiled is ever read by main. Unset or anything else, main.c is neither keyed nor cached. BuildLean, which
// reads no environment, never is.
const objectTrustVariable = "ADAMIC_NATIVE_OBJECT_TRUST"

// objectTrust is objectTrustVariable as this process reads it. It's a function, never a package variable whose
// initializer reads it: an initializer runs in every build the package links, so runtimeproducts' census would count
// the read as reached by the runtime archive's build and the lean build, which never key an object
// (TestTheRuntimeBuildReachesOnlyItsDeclaredFiles, TestTheLeanBuildReachesOnlyItsDeclaredFiles).
func objectTrust() string {
	return os.Getenv(objectTrustVariable)
}

// errorUncachedObject is a reason main.c gets no key: its compile reads something the key can't account for.
var errorUncachedObject = errors.New("native: main.c compiles uncached")

// objectPlaceholders are the per-build places a compile's prefix maps take out of its object, each by the name it is
// mapped to (linkOne's maps and native_runtime.ClangIn's toolMaps), and the placeholder the key writes it as: the build
// directory, random per build, the runtime archive's directory, under each machine's cache, and where the compiler is
// installed. The argv names each of them in its map, and in a Debug build names the build directory in main.c's path
// and the -I.
var objectPlaceholders = map[string]string{
	"/adamic-build":    "<build>",
	"/adamic-runtime":  "<runtime>",
	"/adamic-compiler": "<compiler>",
}

// An objectPlace is one spelling of a per-build place as a compile's -ffile-prefix-map gives it: what the map rewrites
// it to in what the object records, and what the key writes it as.
type objectPlace struct {
	spelling, mapped, placeholder string
}

// objectPlaces are the per-build places arguments map out of the object (objectPlaceholders), every spelling a map
// gives, in the order clang tries its macro prefix maps, a std::map sorted by std::greater: a spelling another begins
// with comes after it, so the longer one wins.
func objectPlaces(arguments []string) []objectPlace {
	var places []objectPlace
	for _, argument := range arguments {
		mapping, found := strings.CutPrefix(argument, "-ffile-prefix-map=")
		if !found {
			continue
		}
		// clang splits a map at its first =, so a spelling never holds one.
		spelling, mapped, _ := strings.Cut(mapping, "=")
		if placeholder, perBuild := objectPlaceholders[mapped]; perBuild && spelling != "" {
			places = append(places, objectPlace{spelling, mapped, placeholder})
		}
	}
	sort.Slice(places, func(left, right int) bool { return places[left].spelling > places[right].spelling })
	return places
}

// objectPlaceheld writes every spelling of places in a string as its placeholder.
func objectPlaceheld(places []objectPlace) *strings.Replacer {
	var pairs []string
	for _, place := range places {
		pairs = append(pairs, place.spelling, place.placeholder)
	}
	return strings.NewReplacer(pairs...)
}

// objectMarkersMapped is preprocessed with the path of each line marker rewritten as the compile's prefix maps rewrite
// a path in the object. clang 20 applies no prefix map to -E's line markers, in a release build or a Debug one (Golem,
// clang 20.1.8), only to __FILE__, whose expansion is mapped already. A marker is `# <line> "<path>"` and its flags, 1
// to 4, at a line's start; only the start of its path is rewritten, its line and flags kept exactly. The cases:
//   - main.c: "main.c" in a release or sanitized build, untouched, and in a Debug build, which compiles it by its absolute
//     path, "<build directory>/main.c", rewritten to "/adamic-build/main.c". A Debug build's own #line resets name it
//     "main.c", untouched.
//   - The runtime's headers: "runtime/adamic.h", through the build directory's link, untouched, and in a Debug build,
//     which searches the link by its absolute path, "<build directory>/runtime/adamic.h", rewritten to
//     "/adamic-build/runtime/adamic.h". One under the runtime archive's own directory, which no include reaches today,
//     would be rewritten to /adamic-runtime.
//   - clang's own headers (stddef.h, stdbool.h) under its installation's resource directory, rewritten to
//     "/adamic-compiler/lib/clang/<version>/include/...".
//   - The C library's headers (/usr/include), "<built-in>", "<command line>", and the TypeScript files a Debug build's
//     #line directives name, untouched: none is a per-build place.
//
// A path clang escaped, holding a quote or a backslash, may match no spelling and stay as it is, which only keys apart.
func objectMarkersMapped(preprocessed []byte, places []objectPlace) []byte {
	var mapped bytes.Buffer
	mapped.Grow(len(preprocessed))
	for line := range bytes.Lines(preprocessed) {
		mapped.Write(objectMarkerMapped(line, places))
	}
	return mapped.Bytes()
}

// objectMarkerMapped is line with its path's start rewritten by the first of places it begins with, when line is a
// marker; any other line is itself.
func objectMarkerMapped(line []byte, places []objectPlace) []byte {
	rest, marker := bytes.CutPrefix(line, []byte("# "))
	digits := 0
	for digits < len(rest) && rest[digits] >= '0' && rest[digits] <= '9' {
		digits++
	}
	if !marker || digits == 0 || !bytes.HasPrefix(rest[digits:], []byte(` "`)) {
		return line
	}
	start := len(line) - len(rest) + digits + 2
	for _, place := range places {
		if bytes.HasPrefix(line[start:], []byte(place.spelling)) {
			return slices.Concat(line[:start], []byte(place.mapped), line[start+len(place.spelling):])
		}
	}
	return line
}

// An objectRead is one file main.c's preprocessing read, as its dependency list names it, by the inode and change time
// it had once the preprocessing was done.
type objectRead struct {
	name    string
	inode   uint64
	changed int64
}

// objectReadOf is the file name names, from directory when it is relative, by its inode and change time now.
func objectReadOf(directory string, name string) (objectRead, error) {
	path := name
	if !filepath.IsAbs(path) {
		path = filepath.Join(directory, path)
	}
	info, statError := os.Stat(path)
	if statError != nil {
		return objectRead{}, statError
	}
	inode, changed, ok := fileChange(info)
	if !ok {
		return objectRead{}, fmt.Errorf("%s's change time can't be read here", name)
	}
	return objectRead{name: name, inode: inode, changed: changed}, nil
}

// An objectKeying is main.c's key, read before its compile, and what the recheck after the compile reads again: the
// preprocessing, its bytes and every file it read.
type objectKeying struct {
	key string
	// parts are what key hashes, kept so a test can say which part moved it.
	parts []string
	// compile is the compile keyed, whose directory, program and environment every preprocessing runs with.
	compile *exec.Cmd
	// preprocess are the preprocessing's arguments but its outputs: the compile's flags, -E and main.c.
	preprocess   []string
	preprocessed []byte
	reads        []objectRead
}

// objectKeyer is linkOne's compileObject for a build that reads the environment: the object cache for this process's
// trust (objectTrust), in the build cache's two object directories, or none where the trust is neither main nor
// candidate, or where the unit cache is off (unitCacheOff, its variable or a mismatch's mark), which turns this cache
// off with it. Its notes go to notes, the build's (native_runtime.Options.NotesWriter).
func objectKeyer(notes io.Writer) func(
	compile *exec.Cmd,
	source string,
	compileFlags []string,
	program string,
	jobserver *native_runtime.Jobserver,
) error {
	main, cacheDirectoryError := native_runtime.CacheDirectory("native-objects-main")
	if cacheDirectoryError != nil {
		return nil
	}
	candidate, cacheDirectoryError := native_runtime.CacheDirectory("native-objects-candidate")
	if cacheDirectoryError != nil {
		return nil
	}
	units, cacheDirectoryError := native_runtime.CacheDirectory("native-units")
	if cacheDirectoryError != nil {
		return nil
	}
	cache, on := objectCacheFor(objectTrust(), main, candidate, units, notes)
	if !on {
		return nil
	}
	if why, off := unitCacheOff(units); off {
		// Ignored: main.c compiles uncached either way, and notes are the only place this build says why.
		fmt.Fprintf(notes, "native: main.c compiles uncached: %s\n", why)
		return nil
	}
	return cache.compile
}

// An objectCache is where main.c's objects are read and written under one trust, and units the unit cache's directory,
// whose mark a mismatch leaves (markUnitCacheOff), turning both caches off. notes is where it says what it didn't
// cache and why, and a cold check's mismatch: the build's (native_runtime.Options.NotesWriter).
type objectCache struct {
	reads  []string
	writes string
	units  string
	notes  io.Writer
}

// objectCacheFor is the object cache trust reads and writes, of the directories main and candidate, saying its notes to
// notes, and whether trust names one.
func objectCacheFor(trust string, main string, candidate string, units string, notes io.Writer) (objectCache, bool) {
	switch trust {
	case "main":
		return objectCache{reads: []string{main}, writes: main, units: units, notes: notes}, true
	case "candidate":
		return objectCache{reads: []string{main, candidate}, writes: candidate, units: units, notes: notes}, true
	}
	return objectCache{}, false
}

// compile makes main.o in the compile's directory: copied from the first of the cache's directories holding an object
// under main.c's key, or compiled, and once its recheck passed, stored in the directory the cache writes. A compile the
// key can't account for compiles uncached, and says why. With unitCheckVariable set, every hit compiles too and the two
// objects are compared: a mismatch prints UnitMismatchPrefix's line, marks the unit cache off, and is the cold object.
func (cache objectCache) compile(
	compile *exec.Cmd,
	source string,
	compileFlags []string,
	program string,
	jobserver *native_runtime.Jobserver,
) error {
	keying, newObjectKeyingError := newObjectKeying(compile, source, compileFlags, program, jobserver)
	if errors.Is(newObjectKeyingError, errorUncachedObject) {
		// Ignored: main.c compiles uncached either way, and notes are the only place this build says why.
		fmt.Fprintln(cache.notes, newObjectKeyingError)
		clang, compileMainError := compileMain(compile, jobserver)
		if compileMainError != nil {
			return compileMainError
		}
		native_runtime.BuildLog("cCompile", "main.c", "", "off", clang)
		return nil
	}
	if newObjectKeyingError != nil {
		return newObjectKeyingError
	}
	return cache.compileKeyed(keying, compile, jobserver)
}

// compileKeyed is compile once main.c is keyed, a step of its own so a test can move an input between the key and the
// compile.
func (cache objectCache) compileKeyed(
	keying *objectKeying,
	compile *exec.Cmd,
	jobserver *native_runtime.Jobserver,
) error {
	object := filepath.Join(compile.Dir, "main.o")
	for _, directory := range cache.reads {
		cached, found, whole := objectEntry(filepath.Join(directory, keying.key))
		if !found {
			continue
		}
		if !whole {
			// A crash or a disk mid-write: the entry's bytes aren't the ones its sum names, so it's passed over as a
			// miss.
			// Ignored: the entry is passed over either way, and notes are the only place this build says why.
			fmt.Fprintf(
				cache.notes,
				"native: main.c's object under %s in %s isn't the bytes its sum names; it isn't used\n",
				keying.key,
				directory,
			)
			continue
		}
		return cache.hit(keying.key, cached, object, compile, jobserver)
	}
	clang, compileMainError := compileMain(compile, jobserver)
	if compileMainError != nil {
		return compileMainError
	}
	// clang compiled it, so it is a miss whether or not it's stored.
	native_runtime.BuildLog("cCompile", "main.c", keying.key, "miss", clang)
	if differs := keying.recheck(jobserver); differs != "" {
		// Ignored: the object is left unstored either way, and notes are the only place this build says why.
		fmt.Fprintf(cache.notes, "native: main.c's object isn't stored: %s\n", differs)
		return nil
	}
	return cache.store(keying.key, object)
}

// objectSumName is the file beside an entry's main.o holding the sha256 of its bytes, written by store and checked by
// every read (objectEntry), so an object torn by a crash or a disk mid-write is never linked.
const objectSumName = "main.o.sha256"

// objectEntry reads the object an entry holds: its bytes, whether the entry holds a main.o at all, and whether the
// bytes are whole, the sha256 its sum file names. An entry with no sum, a sum that doesn't read, or bytes that don't
// hash to it is found but not whole.
func objectEntry(entry string) ([]byte, bool, bool) {
	found, ok := native_runtime.CachedFile(filepath.Join(entry, "main.o"))
	if !ok {
		return nil, false, false
	}
	cached, readError := os.ReadFile(found)
	if readError != nil {
		return nil, true, false
	}
	sum, readError := os.ReadFile(filepath.Join(filepath.Dir(found), objectSumName))
	if readError != nil {
		return nil, true, false
	}
	return cached, true, string(bytes.TrimSpace(sum)) == fmt.Sprintf("%x", sha256.Sum256(cached))
}

// hit copies cached, the object found under key, to object, never linking the cache's file in place, unless
// unitCheckVariable asks every hit compiled again: then compile makes object, and a cached object other than it is a
// mismatch.
func (cache objectCache) hit(
	key string,
	cached []byte,
	object string,
	compile *exec.Cmd,
	jobserver *native_runtime.Jobserver,
) error {
	if os.Getenv(unitCheckVariable) == "" {
		var copying time.Duration
		if timedError := native_runtime.Timed(
			&copying,
			func() error { return os.WriteFile(object, cached, 0o644) },
		); timedError != nil {
			return timedError
		}
		native_runtime.BuildLog("cCompile", "main.c", key, "hit", copying)
		return nil
	}
	clang, compileMainError := compileMain(compile, jobserver)
	if compileMainError != nil {
		return compileMainError
	}
	cold, readError := os.ReadFile(object)
	if readError != nil {
		return readError
	}
	if !bytes.Equal(cached, cold) {
		mismatch := unitMismatch{
			Unit:   "main.c",
			Key:    key,
			Cached: fmt.Sprintf("%x", sha256.Sum256(cached)),
			Cold:   fmt.Sprintf("%x", sha256.Sum256(cold)),
			At:     time.Now().UTC(),
		}
		// The cold bytes were compiled from main.c's sources, so they're its object, and the build goes on with them.
		marked := "marked off at " + filepath.Join(cache.units, unitCacheOffName)
		if markUnitCacheOffError := markUnitCacheOff(cache.units, mismatch); markUnitCacheOffError != nil {
			marked = "its mark couldn't be written: " + markUnitCacheOffError.Error()
		}
		// Ignored: the build goes on with the cold object either way, and this line is how Loom's builder hears of the
		// mismatch in the notes, stderr by default; noteUnitMismatch writes it to the build log too.
		fmt.Fprintln(cache.notes, unitMismatchLine(mismatch)+"; the unit cache is "+marked)
		noteUnitMismatch(mismatch, cache.notes)
		native_runtime.BuildLog("cCompile", "main.c", key, "miss", clang)
		return nil
	}
	native_runtime.BuildLog("cCompile", "main.c", key, "hit", clang)
	return nil
}

// store publishes object under key in the directory the cache writes, with its sum beside it, made whole before it's in
// place, as compileUnitAs publishes a unit; an entry another process published first is kept when it's whole, and one
// that isn't (objectEntry) is removed and replaced.
func (cache objectCache) store(key string, object string) error {
	contents, readError := os.ReadFile(object)
	if readError != nil {
		return readError
	}
	if createDirectoryError := os.MkdirAll(cache.writes, 0o755); createDirectoryError != nil {
		return createDirectoryError
	}
	published, temporaryDirectoryError := os.MkdirTemp(cache.writes, ".publish-")
	if temporaryDirectoryError != nil {
		return temporaryDirectoryError
	}
	// Ignored: once a rename below succeeds this directory is gone, and a leftover .publish- directory is never read as
	// an entry, whose name is a key.
	defer os.RemoveAll(published)
	if writeError := os.WriteFile(filepath.Join(published, "main.o"), contents, 0o644); writeError != nil {
		return writeError
	}
	if writeError := os.WriteFile(
		filepath.Join(published, objectSumName),
		fmt.Appendf(nil, "%x\n", sha256.Sum256(contents)),
		0o644,
	); writeError != nil {
		return writeError
	}
	entry := filepath.Join(cache.writes, key)
	renameError := os.Rename(published, entry)
	if renameError == nil {
		return nil
	}
	if _, _, whole := objectEntry(entry); whole {
		return nil
	}
	if _, statError := os.Lstat(entry); statError != nil {
		// Nothing is there, so the rename failed for a reason of its own.
		return renameError
	}
	// The entry there isn't whole: it goes, by its own name, and this object takes its place.
	if removeError := os.RemoveAll(entry); removeError != nil {
		return removeError
	}
	if renameError := os.Rename(published, entry); renameError != nil {
		if _, _, whole := objectEntry(entry); !whole {
			return renameError
		}
	}
	return nil
}

// newObjectKeying reads the key of compile, main.c's compile, which holds source and is compiled with compileFlags by
// the name program, or errUncachedObject naming what the key can't account for: a source that reads the time it's
// compiled, what a split unit's key refuses of the flags, the environment and clang, or a preprocessing that fails,
// which leaves the compile to fail as it would. It runs main.c's preprocessing in the compile's directory, writing
// main.i and main.d there.
func newObjectKeying(
	compile *exec.Cmd,
	source string,
	compileFlags []string,
	program string,
	jobserver *native_runtime.Jobserver,
) (*objectKeying, error) {
	if macro := unitTime.FindString(source); macro != "" {
		return nil, fmt.Errorf("%w: main.c reads %s", errorUncachedObject, macro)
	}
	if unitFlagsRefusalError := unitFlagsRefusal(compileFlags); unitFlagsRefusalError != nil {
		return nil, objectRefusal(unitFlagsRefusalError)
	}
	environmentParts, unitEnvironmentPartsError := unitEnvironmentParts(compile.Env)
	if unitEnvironmentPartsError != nil {
		return nil, objectRefusal(unitEnvironmentPartsError)
	}
	places := objectPlaces(compile.Args[1:])
	placeheld := objectPlaceheld(places)
	// clang's build is read under the compile's flags as the key writes them, and its environment but for PWD, the
	// build directory, so a process reads it once and not once a build.
	var flags []string
	for _, flag := range compileFlags {
		flags = append(flags, placeheld.Replace(flag))
	}
	environment := slices.DeleteFunc(
		slices.Clone(compile.Env),
		func(setting string) bool { return strings.HasPrefix(setting, "PWD=") },
	)
	clang, unitClangError := unitClang(compile.Path, flags, environment)
	if unitClangError != nil {
		return nil, objectRefusal(unitClangError)
	}
	keying := &objectKeying{compile: compile, preprocess: append(slices.Clone(compileFlags), "-E", program)}
	preprocessed, preprocessing, runError := keying.run(jobserver, "main.i", "-MD", "-MF", "main.d")
	if runError != nil {
		return nil, fmt.Errorf("%w: its preprocessing failed: %w", errorUncachedObject, runError)
	}
	keying.preprocessed = preprocessed
	rules, readError := os.ReadFile(filepath.Join(compile.Dir, "main.d"))
	if readError != nil {
		return nil, fmt.Errorf("%w: its preprocessing's dependencies: %w", errorUncachedObject, readError)
	}
	// A name the make rules spell in a way dependencies doesn't read ($$, \#) fails its stat, and refuses. Each file is
	// stated before it's hashed, so bytes that change after the hash move the change time the recheck looks at again.
	var files []string
	seen := map[string]bool{}
	for _, name := range native_runtime.Dependencies(rules) {
		if seen[name] {
			continue
		}
		seen[name] = true
		read, objectReadOfError := objectReadOf(compile.Dir, name)
		if objectReadOfError != nil {
			return nil, fmt.Errorf("%w: a file its preprocessing read: %w", errorUncachedObject, objectReadOfError)
		}
		keying.reads = append(keying.reads, read)
		path := name
		if !filepath.IsAbs(path) {
			path = filepath.Join(compile.Dir, path)
		}
		digest, fileDigestError := fileDigest(path)
		if fileDigestError != nil {
			return nil, fmt.Errorf("%w: a file its preprocessing read: %w", errorUncachedObject, fileDigestError)
		}
		files = append(files, "file "+placeheld.Replace(name)+" "+digest)
	}
	// v1: keyed by main.c preprocessed, every file it read by its bytes, in the dependency list's order, and the
	// compile's arguments, every per-build place a placeholder (#2r9xhqs).
	// The platform is the build's (native_runtime.BuildPlatform), as its flags' --target names it, never this process's
	// (#5xsd2ha).
	goos, goarch := native_runtime.BuildPlatform()
	parts := []string{"adamic-objects-v1", "os " + goos, "arch " + goarch}
	parts = append(parts, clang.parts...)
	parts = append(parts, environmentParts...)
	for _, argument := range compile.Args[1:] {
		parts = append(parts, "argument "+placeheld.Replace(argument))
	}
	parts = append(parts, files...)
	parts = append(parts, fmt.Sprintf("preprocessed %x", sha256.Sum256(objectMarkersMapped(preprocessed, places))))
	keying.key, keying.parts = native_runtime.PartsKey(parts), parts
	native_runtime.BuildLog("cPreprocess", "main.c", keying.key, "off", preprocessing)
	return keying, nil
}

// objectRefusal is err, when it is a split unit key's refusal (errUncachedUnit), as main.c's, and any other error as it
// is.
func objectRefusal(sourceError error) error {
	if !errors.Is(sourceError, errorUncachedUnit) {
		return sourceError
	}
	return fmt.Errorf(
		"%w: %s",
		errorUncachedObject,
		strings.TrimPrefix(sourceError.Error(), errorUncachedUnit.Error()+": "),
	)
}

// run runs main.c's preprocessing, writing output and whatever more arguments ask, in the compile's directory under
// exactly its environment, and is the bytes written to output and how long clang ran, timed inside its jobserver.Hold
// so a token's wait isn't counted.
func (keying *objectKeying) run(
	jobserver *native_runtime.Jobserver,
	output string,
	arguments ...string,
) ([]byte, time.Duration, error) {
	command := native_runtime.ClangIn(
		keying.compile.Dir,
		keying.compile.Path,
		slices.Concat(keying.preprocess, arguments, []string{"-o", output})...,
	)
	command.Env = keying.compile.Env
	var combined []byte
	var clang time.Duration
	if holdError := jobserver.Hold(func() error {
		return native_runtime.Timed(&clang, func() (combinedOutputError error) {
			combined, combinedOutputError = command.CombinedOutput()
			return combinedOutputError
		})
	}); holdError != nil {
		return nil, clang, fmt.Errorf("%w\n%s", holdError, combined)
	}
	preprocessed, readError := os.ReadFile(filepath.Join(keying.compile.Dir, output))
	return preprocessed, clang, readError
}

// recheck runs main.c's preprocessing again, after its compile, to a second file, and looks again at every file the
// first read: "" when the bytes are the first's and every file has the inode and change time it had, or what differs,
// in which case the compile may have read other bytes than the key did, and its object may not be stored. The second
// preprocessing writes no dependency list: the first's names every file to look at again, and a file the second reads
// that the first didn't changes the bytes.
func (keying *objectKeying) recheck(jobserver *native_runtime.Jobserver) string {
	var differences []string
	preprocessed, rechecking, runError := keying.run(jobserver, "main.recheck.i")
	switch {
	case runError != nil:
		differences = append(differences, fmt.Sprintf("its preprocessing failed after its compile: %v", runError))
	case !bytes.Equal(preprocessed, keying.preprocessed):
		differences = append(differences, "main.c preprocessed to other bytes after its compile than before it")
	}
	looking := time.Now()
	for _, read := range keying.reads {
		if again, objectReadOfError := objectReadOf(
			keying.compile.Dir,
			read.name,
		); objectReadOfError != nil || again != read {
			differences = append(
				differences,
				read.name+" changed between main.c's key and its recheck (its inode or change time moved)",
			)
		}
	}
	rechecking += time.Since(looking)
	native_runtime.BuildLog("cRecheck", "main.c", keying.key, "off", rechecking)
	return strings.Join(differences, "; ")
}
