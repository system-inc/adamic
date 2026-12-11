package build_cache

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/system-inc/adamic/go/compiler/build_cache/location"
)

// A product's bytes mean the same on every machine (#tqrqx60). Workshop builds each product once and runners fetch it
// by a key that names no machine, so a manifest, an overlay or a mutant's import holding Workshop's /home/ahra/...
// would point nowhere on the runner, and the test reading it would fail as the author's red. A product names the tree
// as <repository>, the build cache as <build cache>, another product (or itself) as <build cache>/<name key>, and a
// gate input by the variable that locates it, such as <ADAMIC_TYPESCRIPT_SOURCE>; Relative writes those names and
// Absolute reads them back against the roots of the machine reading it. A product built here that still names this
// machine fails its build, naming the file (relocatable).
//
// A name key, not a key: a product's key is the read set its traced build measured, known only once Settle has keyed
// it, and it lives under a different directory while it builds (pending), once settled (<key>) and when built for this
// machine alone (local/<declared key>). Its name key is the same in all three, on every machine, so Absolute reads a
// name key back to wherever the reader's cache holds that product (productDirectory). Loom's runner unpacks each
// product with its <key>.inputs and <name key>.reads (#0gcg7vf's shape B), so that lookup needs no network.

// productDirectories maps each product directory this process holds (every one get returned, a build's scratch
// directory while it builds, one productDirectory found) to its name key, and productKeys each name key to the latest
// such directory. Only located and forgotten change them, so productGeneration moves with every change.
var productDirectories, productKeys sync.Map

// productGeneration counts the changes to productDirectories, so relativePlaces knows its places are still whole.
var productGeneration atomic.Int64

// The machinery's part in Relative, Absolute and Resolved comes in through the hooks below, each set in an init of the
// file that owns it. Alone, each is a plain default, so nothing in this file keys, traces, finds or stores a product.

// asKeying runs work as keying: the machinery sets it (trace.go's init) so a trace never records where this machine
// keeps things; alone it just runs work.
var asKeying = func(work func()) { work() }

// productDirectoryOf is where the product named nameKey is on this machine: the machinery sets it (relative.go's init)
// to productDirectory, which looks it up by read sets and journals what it finds; alone it is <cache>/<name key>, as a
// settled key names itself, or the name as it is when this machine has no build cache, so the read fails naming it.
var productDirectoryOf = func(nameKey string) string {
	cache, cacheError := cacheLocation()
	if cacheError != nil {
		return "<build cache>/" + nameKey
	}
	return filepath.Join(cache, nameKey)
}

// isProductDirectory says whether directory is a product: the machinery sets it (relative.go's init) to isProduct,
// which knows the cache's layout and a trace's pending directory; alone it is a directory this process holds.
var isProductDirectory = func(directory string) bool {
	_, ok := productDirectories.Load(directory)
	return ok
}

// foundProduct records that reading directory is reading the product named nameKey: the machinery sets it (trace.go's
// init) to journal a found entry; alone it records nothing.
var foundProduct = func(nameKey, directory string) {
	// Alone, no trace is listening, so there is nothing to journal.
}

// Relative rewrites this machine's paths in value to the roots a reader supplies: the repository becomes <repository>,
// a product directory <build cache>/<name key> (every product this process got, an uncached build's temporary
// directory too, and a product's own directory while it builds), the build cache <build cache>, and a directory an
// ADAMIC_ variable locates <ADAMIC_NAME>. A path
// outside them all stays as it is, and relocatable refuses a product that holds one of this machine's.
func Relative(value string) string {
	relative := value
	for _, place := range relativePlaces() {
		relative = replacePath(relative, place.path, place.name)
	}
	return relative
}

// madePlaces is what Relative's places were made from, the product directories this process held (productGeneration)
// and its environment, and the places.
type madePlaces struct {
	generation  int64
	environment string
	places      []place
}

var relativeMade atomic.Pointer[madePlaces]

// relativePlaces are Relative's places, longest first, made again only when a product directory was located or
// forgotten or the environment changed, and made as keying. Making them stats every ADAMIC_ variable's value and
// resolves every place, a stat per path element, each one a stop under a trace, and a loader calls Relative for every
// path it displays: lint's profile lowering called it about 8,400 times, 2.3 million stats, 9.7 s untraced and 637 s
// traced (Home, Oct 12), so lint's four ProfileCompilation product tests ran past go test's 14 minutes under the trace
// and fell back untraced. Where this machine keeps things is never what a product read.
func relativePlaces() []place {
	generation, environment := productGeneration.Load(), strings.Join(os.Environ(), "\x00")
	if made := relativeMade.Load(); made != nil && made.generation == generation && made.environment == environment {
		return made.places
	}
	var found []place
	add := func(path, name string) {
		for _, candidate := range []string{filepath.Clean(path), resolved(path)} {
			if candidate != "" && candidate != string(filepath.Separator) {
				found = append(found, place{candidate, name})
			}
		}
	}
	asKeying(func() {
		productDirectories.Range(func(directory, key any) bool {
			path, isPath := directory.(string)
			nameKey, isNameKey := key.(string)
			if !isPath || !isNameKey {
				// Invariant: located stores a directory's path under its name key, both strings.
				panic(fmt.Sprintf("build_cache: productDirectories holds %T under %T", key, directory))
			}
			add(path, "<build cache>/"+nameKey)
			return true
		})
		cache, cacheError := cacheLocation()
		if cacheError == nil {
			add(cache, "<build cache>")
		}
		// Loom copies what this process writes into the build cache, so the output directory reads as the cache does.
		if output, outputLocationError := outputLocation(); outputLocationError == nil &&
			(cacheError != nil || output != cache) {
			add(output, "<build cache>")
		}
		if root, repositoryRootError := repositoryRoot(); repositoryRootError == nil {
			add(root, "<repository>")
		}
		for name, directory := range locations() {
			add(directory, "<"+name+">")
		}
	})
	sort.SliceStable(found, func(left, right int) bool { return len(found[left].path) > len(found[right].path) })
	relativeMade.Store(&madePlaces{generation, environment, found})
	return found
}

var productName = regexp.MustCompile(`<build cache>/[0-9a-f]{64}`)
var locationName = regexp.MustCompile(`<ADAMIC_[A-Z0-9_]+>`)

// cachePath is <build cache> and the path after it, by replacePath's path bytes.
var cachePath = regexp.MustCompile(`<build cache>((?:/[A-Za-z0-9._+@~-]+)*)`)

// Absolute is Relative read back on this machine: <build cache>/<name key> is that product's directory here
// (productDirectory), <build cache> the build cache, <repository> the repository, and <ADAMIC_NAME> where this
// machine's ADAMIC_NAME locates it (left as it is when unset, so the read fails naming it). While this process writes
// to an output directory of its own (location.OutputDirectoryVariable), a path under <build cache> is read under the
// first root that holds it (cachedPath).
func Absolute(value string) string {
	cache, cacheError := cacheLocation()
	absolute := productName.ReplaceAllStringFunc(value, func(name string) string {
		return productDirectoryOf(strings.TrimPrefix(name, "<build cache>/"))
	})
	// With no build cache on this machine (a sandbox that names none), <build cache> is left as it is, so the read
	// fails naming it, as an unset ADAMIC_ variable's name does.
	switch roots, rootsError := location.Roots(); {
	case cacheError == nil && rootsError == nil && len(roots) > 1:
		absolute = cachePath.ReplaceAllStringFunc(absolute, func(name string) string {
			return cachedPath(roots, cache, strings.TrimPrefix(name, "<build cache>"))
		})
	case cacheError == nil:
		absolute = strings.ReplaceAll(absolute, "<build cache>", cache)
	}
	if root, repositoryRootError := repositoryRoot(); repositoryRootError == nil {
		absolute = strings.ReplaceAll(absolute, "<repository>", root)
	}
	here := locations()
	return locationName.ReplaceAllStringFunc(absolute, func(name string) string {
		if directory, ok := here[strings.Trim(name, "<>")]; ok {
			return directory
		}
		return name
	})
}

// cachedPath is rest, a path under <build cache> ("" for the cache itself), under the first of roots that holds it, the
// output directory before the build cache, so a reader finds what this process wrote and what Loom copied into the
// cache alike. A path neither holds, and the cache itself, are the build cache's, as they are with one root. Looking is
// keying: where this machine keeps things is never what a product read.
func cachedPath(roots []string, cache, rest string) string {
	if rest == "" {
		return cache
	}
	found := cache + rest
	asKeying(func() {
		for _, root := range roots {
			if _, statError := os.Stat(root + rest); statError == nil {
				found = root + rest
				return
			}
		}
	})
	return found
}

// madeLocations is the environment locations were looked for in, and what they found. Nothing writes found once made.
type madeLocations struct {
	environment string
	found       map[string]string
}

var locationsMade atomic.Pointer[madeLocations]

// statLocation is os.Stat, for locations: a test asks whether it ran as keying.
var statLocation = os.Stat

// locations are the directories this machine's ADAMIC_ variables name (ADAMIC_TYPESCRIPT_SOURCE, a library's npm
// install), by variable, absolute. The build cache's own variable is <build cache>, and so is the output directory's
// (location.OutputDirectoryVariable), whose products Loom copies into the cache. They're looked for once per
// environment, as keying (relativePlaces): Absolute runs once per name it reads back, too.
func locations() map[string]string {
	environment := os.Environ()
	joined := strings.Join(environment, "\x00")
	if made := locationsMade.Load(); made != nil && made.environment == joined {
		return made.found
	}
	found := map[string]string{}
	asKeying(func() {
		for _, variable := range environment {
			name, value, _ := strings.Cut(variable, "=")
			if !strings.HasPrefix(name, "ADAMIC_") ||
				name == "ADAMIC_BUILD_CACHE_DIR" ||
				name == location.OutputDirectoryVariable ||
				value == "" {
				continue
			}
			if info, statLocationError := statLocation(value); statLocationError == nil && info.IsDir() {
				if absolute, absolutePathError := filepath.Abs(value); absolutePathError == nil {
					found[name] = absolute
				}
			}
		}
	})
	locationsMade.Store(&madeLocations{joined, found})
	return found
}

// textFiles calls each with every text file under directory: a regular file holding no zero byte in its first 8000
// (a binary's paths are debug information no test reads, and native prefix maps are their own work), outside a macOS
// .dSYM bundle.
func textFiles(directory string, each func(file string, content []byte, mode fs.FileMode) error) error {
	return readFiles(directory, false, each)
}

// dataFormats are binary formats a product writes as data a test reads back, never a binary's debug information, so
// relocatable reads their paths as it reads text's (landable-13b: estree's program.gob named its random build
// directory, and the zero-byte skip let it through to the key check). Nothing rewrites them: a name Relative writes
// changes a string's length, which gob records beside it.
var dataFormats = []string{".gob"}

// readFiles is textFiles, and with data, every file in one of dataFormats too. A directory reached through a link is
// read where it points (ProductRoot), and each file is named under directory as given.
func readFiles(directory string, data bool, each func(file string, content []byte, mode fs.FileMode) error) error {
	root, productRootError := ProductRoot(directory)
	if productRootError != nil {
		return productRootError
	}
	return filepath.WalkDir(root, func(file string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		named := file
		if relative, relativePathError := filepath.Rel(root, file); relativePathError == nil {
			named = filepath.Join(directory, relative)
		}
		if entry.IsDir() {
			if strings.HasSuffix(entry.Name(), ".dSYM") {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		content, readError := os.ReadFile(named)
		if readError != nil {
			return readError
		}
		if bytes.IndexByte(content[:min(len(content), 8000)], 0) >= 0 &&
			!(data && slices.Contains(dataFormats, filepath.Ext(named))) {
			return nil
		}
		info, infoError := entry.Info()
		if infoError != nil {
			return infoError
		}
		return each(named, content, info.Mode())
	})
}

// RelativeFiles rewrites every text file under directory through Relative, for a build that writes files naming this
// tree for its own steps (a mutant port whose imports reach back into the repository, which the build then lowers)
// and ends by making them a product's: the last step of its build, before Product scans and publishes it. A reader
// that hands those files to a tool reads them through Resolved.
func RelativeFiles(directory string) error {
	return textFiles(directory, func(file string, content []byte, mode fs.FileMode) error {
		if relative := Relative(string(content)); relative != string(content) {
			return os.WriteFile(file, []byte(relative), mode.Perm())
		}
		return nil
	})
}

// resolvedDirectories holds each directory Resolved has answered in this process, and resolvedCopies each copy it made
// or found, by the name key of the product it copies, which is how a key names the copy (portable).
var resolvedDirectories, resolvedCopies sync.Map

// Resolved is a product's directory as this machine reads it, for a reader that hands its files to a tool that can't
// read Relative's names itself (node running a mutant port, the loader lowering it): a copy beside the product whose
// text files are read back through Absolute, made once per machine and roots, or the product itself when no file holds
// a name. The copy is never a product and never published; the product itself stays as it was built, and a key that
// names a file in the copy names it in the product, <build cache>/<name key>/... (places). A directory that
// isn't a product (a package's own, which a caller may pass alike) is read as it is, and nothing is written beside it.
func Resolved(directory string) (string, error) {
	if found, ok := resolvedDirectories.Load(directory); ok {
		place, isPlace := found.(string)
		if !isPlace {
			// Invariant: resolvedDirectories holds only the paths Resolved stores.
			panic(fmt.Sprintf("build_cache: resolvedDirectories holds %T for %s", found, directory))
		}
		return place, nil
	}
	if !isProductDirectory(directory) {
		resolvedDirectories.Store(directory, directory)
		return directory, nil
	}
	named := false
	textFilesError := textFiles(directory, func(_ string, content []byte, _ fs.FileMode) error {
		named = named || Absolute(string(content)) != string(content)
		return nil
	})
	if textFilesError != nil || !named {
		if textFilesError == nil {
			resolvedDirectories.Store(directory, directory)
		}
		return directory, textFilesError
	}
	// The copy depends on where this machine keeps what Absolute reads names against, so two checkouts sharing one
	// cache each get their own, and so does a process writing to an output directory of its own, whose copy reads a
	// product there.
	roots := []string{Absolute("<repository>"), Absolute("<build cache>")}
	for name, where := range locations() {
		roots = append(roots, name+"="+where)
	}
	if output, outputLocationError := outputLocation(); outputLocationError == nil &&
		output != Absolute("<build cache>") {
		roots = append(roots, location.OutputDirectoryVariable+"="+output)
	}
	sort.Strings(roots)
	sum := sha256.Sum256([]byte(strings.Join(roots, "\n")))
	// Beside the product, at its place under the output directory when it sits in a build cache this process only reads
	// (location.WritePlace), and found next time at either.
	beside := filepath.Join(
		filepath.Dir(directory),
		"."+filepath.Base(directory)+".resolved-"+hex.EncodeToString(sum[:6]),
	)
	place, found := existingPlace(beside)
	if !found {
		place = location.WritePlace(beside)
		if place != beside {
			if createDirectoryError := os.MkdirAll(filepath.Dir(place), 0o755); createDirectoryError != nil {
				return "", createDirectoryError
			}
		}
		lock, openError := os.OpenFile(place+".lock", os.O_CREATE|os.O_RDWR, 0o644)
		if openError != nil {
			return "", openError
		}
		if flockError := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); flockError != nil {
			if closeError := lock.Close(); closeError != nil {
				return "", errors.Join(flockError, closeError)
			}
			return "", flockError
		}
		// The copy is whole or absent by the time the lock is let go, so a lock that won't let go changes nothing this
		// call returns.
		// Ignored: the lock file is never written, so a close that fails loses nothing, and the kernel frees the
		// descriptor, its lock with it, even when close reports an error.
		defer lock.Close()
		// Ignored: the close deferred above runs after this and releases the lock with its descriptor, so an unlock
		// that fails is released there.
		defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
		if existing, found := existingPlace(beside); found {
			place = existing
		} else if resolveError := resolve(directory, place); resolveError != nil {
			return "", resolveError
		}
	}
	// Under a trace, reading the copy is reading the product (trace.go's found entries). A key names the copy as it
	// names the product, <build cache>/<name key> (places); a directory this process doesn't hold is named by its own
	// base.
	nameKey := filepath.Base(directory)
	if held, ok := productDirectories.Load(directory); ok {
		heldNameKey, isNameKey := held.(string)
		if !isNameKey {
			// Invariant: located stores a directory's name key, a string.
			panic(fmt.Sprintf("build_cache: productDirectories holds %T for %s", held, directory))
		}
		nameKey = heldNameKey
		foundProduct(nameKey, place)
	}
	resolvedCopies.Store(place, nameKey)
	resolvedDirectories.Store(directory, place)
	return place, nil
}

// resolve copies directory to place whole, each text file through Absolute, by way of a scratch directory renamed into
// place, so a copy on disk is always complete.
func resolve(directory, place string) error {
	root, productRootError := ProductRoot(directory)
	if productRootError != nil {
		return productRootError
	}
	scratch, temporaryDirectoryError := os.MkdirTemp(filepath.Dir(place), ".resolving-")
	if temporaryDirectoryError != nil {
		return temporaryDirectoryError
	}
	copyError := filepath.WalkDir(root, func(file string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativePathError := filepath.Rel(root, file)
		if relativePathError != nil {
			return relativePathError
		}
		target := filepath.Join(scratch, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", file)
		}
		info, infoError := entry.Info()
		if infoError != nil {
			return infoError
		}
		content, readError := os.ReadFile(file)
		if readError != nil {
			return readError
		}
		if bytes.IndexByte(content[:min(len(content), 8000)], 0) < 0 &&
			!strings.Contains(relative, ".dSYM"+string(filepath.Separator)) {
			content = []byte(Absolute(string(content)))
		}
		return os.WriteFile(target, content, info.Mode().Perm())
	})
	if copyError == nil {
		copyError = os.Rename(scratch, place)
	}
	if copyError != nil {
		if removeError := os.RemoveAll(scratch); removeError != nil {
			return errors.Join(copyError, fmt.Errorf("removing the unfinished copy %s: %w", scratch, removeError))
		}
	}
	return copyError
}

type place struct{ path, name string }

// resolutions counts the paths this process has resolved: a test asks it.
var resolutions atomic.Int64

func resolved(path string) string {
	resolutions.Add(1)
	if value, resolveSymlinksError := filepath.EvalSymlinks(path); resolveSymlinksError == nil {
		return value
	}
	return ""
}

// replacePath replaces path with name where it stands as a whole path: not inside a longer name (/work/adamic in
// /work/adamic-bench stays) and not as the tail of another path (/root in /chroot stays).
func replacePath(value, path, name string) string {
	var built strings.Builder
	rest := value
	for {
		index := strings.Index(rest, path)
		if index < 0 {
			built.WriteString(rest)
			return built.String()
		}
		end := index + len(path)
		before := index == 0 || !pathByte(rest[index-1]) && rest[index-1] != '/'
		after := end == len(rest) || rest[end] == '/' || !pathByte(rest[end])
		built.WriteString(rest[:index])
		if before && after {
			built.WriteString(name)
		} else {
			built.WriteString(path)
		}
		rest = rest[end:]
	}
}

func pathByte(character byte) bool {
	return 'a' <= character && character <= 'z' ||
		'A' <= character && character <= 'Z' ||
		'0' <= character && character <= '9' ||
		strings.IndexByte("._-+@~", character) >= 0
}

// cacheLocation is where products live on this machine (location.BuildCache), the one rule go/compiler/native's caches
// live under too.
func cacheLocation() (string, error) {
	return location.BuildCache()
}

// outputLocation is where this process writes products (location.Output): the build cache, or the directory
// ADAMIC_BUILD_OUTPUT_DIR names, whose products Loom copies into the cache afterwards.
func outputLocation() (string, error) {
	return location.Output()
}

// existingPlace is the first place path is at, under the output directory or the build cache (location.ReadPlaces), the
// output directory's first.
func existingPlace(path string) (string, bool) {
	for _, place := range location.ReadPlaces(path) {
		if _, statError := os.Stat(place); statError == nil {
			return place, true
		}
	}
	return "", false
}

var root struct {
	once      sync.Once
	directory string
	findError error
}

// repositoryRoot is the nearest directory above the working directory holding this module's go.mod.
func repositoryRoot() (string, error) {
	root.once.Do(func() {
		directory, workingDirectoryError := os.Getwd()
		if workingDirectoryError != nil {
			root.findError = workingDirectoryError
			return
		}
		for {
			content, readError := os.ReadFile(filepath.Join(directory, "go.mod"))
			if readError == nil && strings.HasPrefix(string(content), "module github.com/system-inc/adamic\n") {
				root.directory = directory
				return
			}
			parent := filepath.Dir(directory)
			if parent == directory {
				root.findError = errors.New("build_cache: no adamic go.mod above the working directory")
				return
			}
			directory = parent
		}
	})
	return root.directory, root.findError
}

// ProductRoot is where a walk over a product directory starts: what directory resolves to when it is a link, and every
// walk rooted at a product goes through it, a test's included (graphql/printer's printerWalk, mega's run 2). Loom's
// runner links each product a unit fetched into the unit's cache from the box's shared products, and filepath.WalkDir
// visits a link at its root as one entry, never what it points to. Mega's run 1 (Oct 12): every product read through
// another was valued as one link line naming that box's path, and missed on every runner; run 2: Resolved found no text
// file in estree's mutant port, so node read its <repository> imports raw. Links inside a product are its own, and
// stay.
func ProductRoot(directory string) (string, error) {
	if info, statError := os.Lstat(directory); statError != nil || info.Mode()&fs.ModeSymlink == 0 {
		return directory, nil
	}
	return filepath.EvalSymlinks(directory)
}
