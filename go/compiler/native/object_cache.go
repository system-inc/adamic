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
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache/location"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// An objectCache is where main.c's objects are read and written under one trust, and units the unit cache's directory,
// whose mark a mismatch leaves (markUnitCacheOff), turning both caches off. notes is where it says what it didn't
// cache and why, and a cold check's mismatch: the build's (native_runtime.Options.NotesWriter).
type objectCache struct {
	reads  []string
	writes string
	units  string
	notes  io.Writer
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
	// The products settle's find pass builds nothing: a miss fails its test, which then settles for real.
	if location.FindOnly() {
		return location.FindMissing("native main.c object under " + keying.key)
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
	// The products settle's find pass compiles nothing, so a hit is never checked cold there.
	if os.Getenv(unitCheckVariable) == "" || location.FindOnly() {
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
