package build_cache

import (
	"cmp"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache/location"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// A product's key is its read set (#vt46geg): what its last traced build read, evaluated on the tree at hand. The
// declared Files key every file under a directory a product might read (178 products named all of libraries/cohere/, so
// a cohere bump rebuilt 584 of 647); a measured read set names only what the build opened, listed, stat'ed or looked
// for and missed, so a change misses only the products that read it.
//
// A deterministic build whose every read answers the same makes the same bytes, so a read set is sound for any tree
// on which it evaluates the same, data-dependent reads included: a build that reads another file when one changes
// read the one that changed. A read set is written only by Workshop's traced builds (trace.go, settle.go), which
// refuse a build that read something no key can name. Its name key holds what isn't a file (the name, flags and tool
// reports, made portable), and the read set what is:
//
//   - tree entries, by path relative to the repository: a file's content and exec bit, a directory's listing of what
//     the tree carries, or only whether a path exists and as what (a stat, or a lookup that missed);
//   - the recipe, the test binary's linked packages (its Go files, directories, go.mod and go.sum), since strace can't
//     see what a build does in process;
//   - other products, by their name key, valued at the key that product has on the same tree;
//   - the Go release, and each tool from Workshop's tools directory, by its report;
//   - paths above the tree and in the home directory that were only looked for, by whether and as what they exist.
//
// The sets live beside the products as <name key>.reads, the last few kept, newest first, since a product's reads can
// change with the tree. A product is found when one set's key names a product in the cache; a miss names the entries
// whose values differ from the ones its newest set recorded.
const keptSets = 4

// keptPinned is how many sets pinned to a tree a file keeps past keptSets, the newest first (keptSetsOf). A tree's own
// cache is gone or carried as a seed, under another path, by the next tree, so its pins end with it. A cache that lives
// past one tree under one path, adamic's own default one on a developer's machine, would hold every pin a reader ever
// made, so pins are capped there too. A set dropped past the cap fails closed: its reader misses and builds again.
// A tree builds one name key at most once for each test that settles it, and block 165 had 46 such lint shards.
const keptPinned = 64

// readsVersion versions the read set file and every key derived from it. v4: a product read is valued by its bytes
// (productDigest), where v3 valued it by its key.
const readsVersion = "buildcache reads v4"

type readSet struct {
	Recorded string      `json:"recorded"`
	Key      string      `json:"key"`
	Trace    string      `json:"trace"`
	Entries  []readEntry `json:"entries"`
	Drift    *drift      `json:"drift,omitempty"`
	// Lean is a set keyed by the lean recipe (leanRecipeOf, #earlycut), so a lookup under Loom's switch refuses it
	// (leanKeysOff): while a lean hole is open, no lean key is matched, built or found.
	Lean bool `json:"lean,omitempty"`
	// Pinned names the tree, by its cache (pinTree), in which a set settled after this one read its product: the file
	// keeps it there however many sets settle after it, and the union never folds it away, so that reader's product
	// entry still finds these bytes (#xjqwsad). In another tree it's an ordinary set.
	Pinned string `json:"pinned,omitempty"`
}

// A readEntry is one thing the build read, by kind: content, listing, package listing (a recipe's linked package's
// directory, by its non-test Go source files alone), exists or link (paths in the tree), above (paths
// above the tree, relative to it), above cache (paths beside the build cache's parents, relative to it), home (paths in
// the home directory, ~-relative), absolute (any other path only looked for, by whether and as what it exists), product
// (a name key), tool (a path under the tools directory, exec'd), toolset (a tools directory read but not run), go (the
// release), system (a machine file, by the dpkg package that installed it unchanged or by itself), filesystem (case:
// whether the file system is case-sensitive, which osvfs asks as it starts), settings (the build settings of the
// binary that ran the build), module (a Go module the build reaches, by its graph and path) or module graph (the
// graph's go.mod files, by what they say beyond their modules: moduleTreeValue). Value is what it was when recorded,
// shortened, so a miss can name what changed; the key hashes the full value.
type readEntry struct {
	Kind  string `json:"kind"`
	Path  string `json:"path"`
	Value string `json:"value,omitempty"`
}

// drift is the declared Files held against the measured reads: the tripwire Kirk kept until traces earn trust.
// Undeclared reads are what today's declared key would miss (a stale product); declared and unread is what it keys
// for nothing.
type drift struct {
	Undeclared      int      `json:"undeclared"`
	UndeclaredPaths []string `json:"undeclaredPaths,omitempty"`
	Unread          int      `json:"unread"`
	UnreadPaths     []string `json:"unreadPaths,omitempty"`
}

// NameKey is the part of a product's address that isn't a file: its name, flags and tool reports as portable spells
// them, and each setting of the environment that changes what a build makes (keyedSettings), but those the inputs say
// can't reach it, and the WASI sysroot's files for one built for WebAssembly (sysrootField), since a traced product is
// found by its name key before any other is made. Its read sets are filed under it.
func NameKey(root string, inputs Inputs) string {
	hash := sha256.New()
	field := func(kind, value string) {
		fmt.Fprintf(hash, "%s %d\n%s\n", kind, len(value), value)
	}
	field("buildcache", readsVersion)
	field("name", portable(root, inputs.Name))
	for _, flag := range inputs.Flags {
		field("flag", portable(root, flag))
	}
	for _, tool := range inputs.Toolchain {
		field("tool", portable(root, tool))
	}
	if machineError := machineFields(root, inputs, field); machineError != nil {
		// A name key has no error to give. get refuses such inputs before it makes one (refusedMachine), and Key says
		// the error, so no product is ever kept or found under this.
		field("unread", machineError.Error())
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func readsPath(cache, nameKey string) string {
	return filepath.Join(cache, nameKey+".reads")
}

// hiddenTraces, while set, makes loadReads leave out every set a run of those traces recorded, so a lookup answers as
// it would once they are retired (RetireTraces asks it before it retires anything). Nothing sets it but a retire that
// holds the cache's graph lock, in a process that does nothing else, and tests that run alone.
var hiddenTraces atomic.Pointer[[]string]

// loadReads is nameKey's read sets where this process writes them (cache), and, when that is an output directory of
// its own, those the build cache holds after them (location.ReadPlaces): the union, the output directory's sets first,
// then each of the cache's that reads other entries. withReads writes the whole union back to the output directory, so
// what Loom copies into the cache holds every set either held.
func loadReads(cache, nameKey string) (readsFile, error) {
	var union readsFile
	for index, path := range location.ReadPlaces(readsPath(cache, nameKey)) {
		file, readsAtError := readsAt(path)
		if readsAtError != nil {
			return readsFile{}, readsAtError
		}
		if index == 0 {
			union = file
		} else {
			union = unionReads(union, file)
		}
	}
	if hidden := hiddenTraces.Load(); hidden != nil {
		union.Sets = slices.DeleteFunc(
			slices.Clone(union.Sets),
			func(set readSet) bool { return slices.Contains(*hidden, set.Trace) },
		)
	}
	return union, nil
}

// readsAt is the read sets file at path: none when it isn't there or is another version's.
func readsAt(path string) (readsFile, error) {
	content, readError := os.ReadFile(path)
	if errors.Is(readError, fs.ErrNotExist) {
		return readsFile{}, nil
	}
	if readError != nil {
		return readsFile{}, readError
	}
	var file readsFile
	if decodeError := json.Unmarshal(content, &file); decodeError != nil {
		return readsFile{}, fmt.Errorf("%s: %w", path, decodeError)
	}
	if file.Version != readsVersion {
		return readsFile{}, nil
	}
	return file, nil
}

// unionReads is newer's sets, then each of older's that reads entries none of newer's does: a set of the same entries
// in both is the same set, valued later in newer, as recordReads keeps it. A set newer retires (Retired) is left out of
// older's, since newer is the later file and gave it up; older's own Retired joins newer's, less any a set of newer's
// holds, which newer recorded after anyone retired it. Only newer's Retired drops a set: older's is about sets older
// than older.
func unionReads(newer, older readsFile) readsFile {
	switch {
	case older.Version == "":
		return newer
	case newer.Version == "":
		return older
	}
	union := readsFile{
		Version: newer.Version,
		Name:    cmp.Or(newer.Name, older.Name),
		Sets:    slices.Clone(newer.Sets),
		applied: map[string]bool{},
	}
	maps.Copy(union.applied, newer.applied)
	maps.Copy(union.applied, older.applied)
	held := map[string]bool{}
	for _, set := range newer.Sets {
		held[setId(set)] = true
	}
	union.Retired = slices.DeleteFunc(
		sortedRetired(newer.Retired, older.Retired),
		func(id string) bool { return held[id] },
	)
	for _, set := range older.Sets {
		if id := setId(set); slices.Contains(newer.Retired, id) && !held[id] {
			union.applied[id] = true
			continue
		}
		if !slices.ContainsFunc(newer.Sets, func(kept readSet) bool { return sameEntries(kept.Entries, set.Entries) }) {
			union.Sets = append(union.Sets, set)
		}
	}
	return union
}

// setId is what makes a set the set it is, as a retirement names it: the sha256, in hex, of its key and its entries as
// encoding/json writes them, each without insignificant space, joined by one space. It is Loom's readSetIdentity
// (builder/copyin.go) hashed, which reads the same bytes out of the file, so each side's retirements name the sets the
// other holds.
func setId(set readSet) string {
	key, encodeKeyError := json.Marshal(set.Key)
	if encodeKeyError != nil {
		// Invariant: a string always encodes as JSON.
		panic(encodeKeyError)
	}
	entries, encodeEntriesError := json.Marshal(set.Entries)
	if encodeEntriesError != nil {
		// Invariant: entries whose fields are strings always encode as JSON.
		panic(encodeEntriesError)
	}
	sum := sha256.Sum256([]byte(string(key) + " " + string(entries)))
	return hex.EncodeToString(sum[:])
}

// sortedRetired is the identities of every list, sorted, each once: the one order a file's Retired is written in, so
// two writers that retire the same sets in another order write one file.
func sortedRetired(lists ...[]string) []string {
	all := slices.Concat(lists...)
	slices.Sort(all)
	return slices.Compact(all)
}

// recordReads puts set first among nameKey's sets, replacing one that reads the same entries, unless that one is pinned
// to this tree: a set settled after it reads its product by its bytes, which a set of the same entries valued otherwise
// doesn't give (#xjqwsad, Adam's shape: rerecord's write in the tree's own build stranded the reader it named).
func recordReads(cache, nameKey, name string, set readSet) error {
	tree := pinTree(cache)
	return withReads(cache, nameKey, func(file *readsFile) error {
		file.Name = name
		file.Sets = append([]readSet{set}, slices.DeleteFunc(file.Sets, func(kept readSet) bool {
			return kept.Pinned != tree && sameEntries(kept.Entries, set.Entries)
		})...)
		return nil
	})
}

// withReads changes nameKey's read sets under a lock every writer on the machine takes, so two settlements of one
// product never lose each other's reads: change reads the file, changes it, and it is written whole by rename, the
// newest keptSets sets kept. cache is where this process writes: the lock, the temporary file and the file itself are
// all there, and the file read is loadReads' union with what the build cache holds.
func withReads(cache, nameKey string, change func(file *readsFile) error) error {
	lock, openError := os.OpenFile(readsPath(cache, nameKey)+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if openError != nil {
		return openError
	}
	// Ignored: the lock file is never written, so a close that fails loses nothing, and the kernel frees the
	// descriptor, its lock with it, even when close reports an error.
	defer lock.Close()
	if flockError := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); flockError != nil {
		return flockError
	}
	// Ignored: the close deferred above runs after this and releases the lock with its descriptor, so an unlock that
	// fails is released there.
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	file, loadReadsError := loadReads(cache, nameKey)
	if loadReadsError != nil {
		return loadReadsError
	}
	if changeError := change(&file); changeError != nil {
		return changeError
	}
	file.Version = readsVersion
	file.Sets = keptSetsOf(file.Sets, pinTree(cache))
	file.settleRetired()
	encoded, encodeError := json.MarshalIndent(file, "", "\t")
	if encodeError != nil {
		return encodeError
	}
	temporary, createTemporaryError := os.CreateTemp(cache, ".reads-")
	if createTemporaryError != nil {
		return createTemporaryError
	}
	_, writeError := temporary.Write(append(encoded, '\n'))
	if writeError == nil {
		writeError = temporary.Close()
	}
	if writeError != nil {
		if removeError := os.Remove(temporary.Name()); removeError != nil {
			return errors.Join(writeError, removeError)
		}
		return writeError
	}
	return os.Rename(temporary.Name(), readsPath(cache, nameKey))
}

// lockReadsGraph takes the lock, one for the whole of cache, that a recorder of a set naming a product holds across its
// reach-back check and its write (recordUnion), and returns what releases it. withReads locks one product's file and
// the check reads every file the set reaches, so two products recorded at once, each naming the other
// (go/compiler/lower's t.Parallel rows), each passed the check before the other wrote and made a ring (Planner's M1).
// It's taken before withReads' lock and never inside it, so no two recorders wait on each other.
func lockReadsGraph(cache string) (func(), error) {
	lock, openError := os.OpenFile(filepath.Join(cache, ".reads-graph.lock"), os.O_CREATE|os.O_RDWR, 0o644)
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

// keptSetsOf is sets trimmed to the newest keptSets, and the newest keptPinned older ones pinned to tree, which leave
// only once the file is carried to another tree or the cap passes them (#xjqwsad: block 165's lint void, the oracle's
// upstream build pushed out of lint-decoded-options-native-setup-v2's file by the builds settled after it in the same
// tree).
func keptSetsOf(sets []readSet, tree string) []readSet {
	var kept []readSet
	pinned := 0
	for index, set := range sets {
		switch {
		case index < keptSets:
			kept = append(kept, set)
		case set.Pinned == tree && pinned < keptPinned:
			kept = append(kept, set)
			pinned++
		}
	}
	return kept
}

// pinTree names the tree a cache serves, for a pin: the cache's own directory, which a tree's build has to itself and a
// seed carried to another tree doesn't share.
func pinTree(cache string) string {
	if absolute, absolutePathError := filepath.Abs(cache); absolutePathError == nil {
		return absolute
	}
	return cache
}

// pinReads pins, in each upstream's file, the set a set just recorded found that upstream by (products: name key to the
// key it was found under), so the file keeps it for this tree (#xjqwsad).
func pinReads(cache string, products map[string]string) {
	tree := pinTree(cache)
	for nameKey, key := range products {
		file, loadReadsError := loadReads(cache, nameKey)
		if loadReadsError != nil ||
			!slices.ContainsFunc(file.Sets, func(set readSet) bool { return set.Key == key && set.Pinned != tree }) {
			continue
		}
		// Ignored: a pin that doesn't land leaves the set unpinned, and a set dropped past the cap fails closed, its
		// reader missing and building again (keptPinned).
		withReads(cache, nameKey, func(file *readsFile) error {
			for index := range file.Sets {
				if file.Sets[index].Key == key {
					file.Sets[index].Pinned = tree
				}
			}
			return nil
		})
	}
}

// sortedEntries is entries without repeats, in the order every machine reads them: by path, then kind.
func sortedEntries(lists ...[]readEntry) []readEntry {
	seen := map[readEntry]bool{}
	var all []readEntry
	for _, entries := range lists {
		for _, entry := range entries {
			bare := readEntry{Kind: entry.Kind, Path: entry.Path}
			if !seen[bare] {
				seen[bare] = true
				all = append(all, bare)
			}
		}
	}
	sort.Slice(all, func(left, right int) bool {
		if all[left].Path != all[right].Path {
			return all[left].Path < all[right].Path
		}
		return all[left].Kind < all[right].Kind
	})
	return all
}

func sameEntries(one, other []readEntry) bool {
	return slices.EqualFunc(
		one,
		other,
		func(left, right readEntry) bool { return left.Kind == right.Kind && left.Path == right.Path },
	)
}

// evaluation is a read set valued on the tree at hand: its key, and each entry's value in order.
type evaluation struct {
	key    string
	values []string
	// products is each product the set reads, by name key, at the key it was found under.
	products map[string]string
}

// evaluate values every entry of set on the tree at root and hashes them under nameKey. A product entry is valued
// at that product's key on the same tree, which needs one of its sets to name a product in the cache; one that
// can't is an error naming it, so the product reading it can't be keyed either.
func evaluate(root, cache, nameKey string, set readSet, depth int, known productMemo) (evaluation, error) {
	// memo is the pass's memo, a new pass's when known is nil.
	memo := known
	if memo == nil {
		memo = productMemo{}
	}
	if depth > 16 {
		return evaluation{}, fmt.Errorf("products read each other more than 16 deep at %s", nameKey[:12])
	}
	hash := sha256.New()
	field := func(kind, value string) {
		fmt.Fprintf(hash, "%s %d\n%s\n", kind, len(value), value)
	}
	field("buildcache", readsVersion)
	field("name key", nameKey)
	result := evaluation{values: make([]string, len(set.Entries)), products: map[string]string{}}
	// The files the set reads by content are asked of git at once, before each is valued (askDirty).
	contents := []string{}
	for _, entry := range set.Entries {
		if entry.Kind == "content" && local(entry.Path) {
			contents = append(contents, filepath.Join(root, filepath.FromSlash(entry.Path)))
		}
	}
	askDirty(root, contents)
	for index, entry := range set.Entries {
		value, product, entryValueError := entryValue(root, cache, entry, depth, memo)
		if entryValueError != nil {
			return evaluation{}, entryValueError
		}
		result.values[index] = value
		if product != "" {
			result.products[entry.Path] = product
		}
		field(entry.Kind+" "+entry.Path, value)
	}
	result.key = hex.EncodeToString(hash.Sum(nil))
	return result, nil
}

// entryValue is entry's value on the tree at root and, for a product it reads, the key that product was found under.
func entryValue(root, cache string, entry readEntry, depth int, known productMemo) (string, string, error) {
	switch entry.Kind {
	case "product":
		found, entryProductError := entryProduct(root, cache, entry, depth+1, known)
		if entryProductError != nil {
			return "", "", entryProductError
		}
		if found.key == "" {
			return "", "", fmt.Errorf(
				"it reads product %s, which has no product for this tree (%s)",
				entry.Path[:12],
				found.why,
			)
		}
		// By the bytes it read, not by the key they're under: another trace settling the same product records the union
		// of both read sets, which moves its key and not its bytes, and a reader keyed by the key went stale with it
		// (home-7's dry run, Oct 11: 6 products, type_aware volume and the two that read it among them).
		digest, productDigestError := productDigest(found.directory)
		return digest, found.key, productDigestError
	case productKeyKind:
		// A test read set's product, by the key it's found under: its set holds every read of the window the test's set
		// leaves out, so the key is what moves with them (#mmpt615).
		found, entryProductError := entryProduct(root, cache, entry, depth+1, known)
		if entryProductError != nil {
			return "", "", entryProductError
		}
		if found.key == "" {
			return "", "", fmt.Errorf(
				"it used product %s, which has no product for this tree (%s)",
				entry.Path[:12],
				found.why,
			)
		}
		return found.key, found.key, nil
	}
	value, treeEntryValueError := treeEntryValue(root, cache, entry)
	return value, "", treeEntryValueError
}

// entryLookups, a key prefix in a productMemo, holds each product entry's answer in the pass by kind, name key and the
// value it recorded, and fallbackWalks, a key, the pass's count against fallbackBound. No name key starts with either.
const (
	entryLookups  = "\x01"
	fallbackWalks = "\x02"
)

// fallbackBound is how many sets one pass's fallbacks evaluate (entryProduct) before every further one takes its
// upstream's newest, as a reader with no match does. A cold tree settles many readers at once, each valued under the
// cache's graph lock (recordUnion), so the walk's time is every waiting settler's. A var, so a test can spend it.
var fallbackBound = 256

// fallbackEvaluations and fallbacksWalked count the sets entryProduct's fallbacks have evaluated in this process and
// the walks they made: a test asks them.
var fallbackEvaluations, fallbacksWalked atomic.Int64

// entryProduct is the product a product entry reads on the tree at root: the newest its name key's sets find, unless
// the entry recorded a value that one doesn't give, when it's the one of those sets, valid on this tree with its
// product here, that gives it (#xjqwsad). Every set valid on this tree is a correct build of the product here, and
// the entry names the bytes (a test set's, the key) its reader's key stands on, so an upstream settled under several
// keys with different bytes in one tree still values as its reader recorded. A set the lookup refuses (refusedSet) is
// never one, and the product is wherever the lookup would find it (existingPlace). Newest stays the fallback.
//
// The pass's memo (known) holds each entry's answer, so a pass walks an upstream's sets once for each value its readers
// recorded, however many readers and their upstreams ask: unheld, each level asked twice (evaluate, then setUpstreams),
// and a cold tree's settle held the cache's graph lock for minutes with 36 settlers behind it (fafa8955, #xjqwsad). And
// a pass evaluates at most fallbackBound sets for every fallback in it; past that, each takes the newest, a miss and
// never another value.
//
// Mutates: known is the pass's memo, which every lookup of the pass shares by design, so an answer found here is each
// later asker's.
func entryProduct(root, cache string, entry readEntry, depth int, known productMemo) (found, error) {
	newest, productForError := productFor(root, cache, entry.Path, depth, known)
	if productForError != nil || newest.key == "" || entry.Value == "" {
		return newest, productForError
	}
	if value, productEntryValueError := productEntryValue(
		entry.Kind,
		newest,
	); productEntryValueError != nil || shortValue(value) == entry.Value {
		return newest, nil
	}
	held := entryLookups + entry.Kind + "\x00" + entry.Path + "\x00" + entry.Value
	if lookup, seen := known[held]; seen {
		if !lookup.done {
			// The walk under way met itself, which only a ring does, and refusedSet keeps a ring's sets out: the
			// newest.
			return newest, nil
		}
		return lookup.result, nil
	}
	lookup := &productLookup{}
	known[held] = lookup
	lookup.result, lookup.done = entryFallback(root, cache, entry, depth, known, newest), true
	return lookup.result, nil
}

// entryFallback is entryProduct's walk of entry's upstream's sets for the one that gives the value entry recorded,
// newest when none does or the pass's fallbackBound is spent.
//
// Mutates: known is the pass's memo, whose count against fallbackBound every fallback of the pass spends from.
func entryFallback(root, cache string, entry readEntry, depth int, known productMemo, newest found) found {
	fallbacksWalked.Add(1)
	file, loadReadsError := loadReads(cache, entry.Path)
	if loadReadsError != nil {
		return newest
	}
	walks, ok := known[fallbackWalks]
	if !ok {
		walks = &productLookup{}
		known[fallbackWalks] = walks
	}
	components := componentsFor(cache, entry.Path, known)
	for _, set := range file.Sets {
		if refusedSet(set, entry.Path, components) != "" {
			continue
		}
		if !spendFallback(entry.Path, walks) {
			return newest
		}
		evaluated, evaluateError := evaluate(root, cache, entry.Path, set, depth, known)
		if evaluateError != nil || evaluated.key == newest.key {
			continue
		}
		directory, ok := existingPlace(filepath.Join(cache, evaluated.key))
		if !ok {
			continue
		}
		candidate := found{key: evaluated.key, directory: directory}
		if value, productEntryValueError := productEntryValue(
			entry.Kind,
			candidate,
		); productEntryValueError == nil && shortValue(value) == entry.Value {
			candidate.upstreams = setUpstreams(root, cache, set, depth, known)
			return candidate
		}
	}
	return newest
}

// spendFallback counts one set evaluation of a fallback against the pass's fallbackBound (walks), and says false once
// the bound is spent, which the build log hears once.
//
// Mutates: walks is the pass's count against fallbackBound, which this spends.
func spendFallback(nameKey string, walks *productLookup) bool {
	if walks.walked >= fallbackBound {
		if !walks.done {
			walks.done = true
			note(
				"reads %s: the pass's fallbacks evaluated %d sets, its bound, so every further one takes its upstream's newest",
				nameKey[:min(12, len(nameKey))],
				fallbackBound,
			)
		}
		return false
	}
	walks.walked++
	fallbackEvaluations.Add(1)
	return true
}

// productEntryValue is what a product entry of kind values product by: its bytes, or a test set's, its key.
func productEntryValue(kind string, product found) (string, error) {
	if kind == productKeyKind {
		return product.key, nil
	}
	return productDigest(product.directory)
}

// treeEntryValue is the value of an entry that isn't a product's.
func treeEntryValue(root, cache string, entry readEntry) (string, error) {
	switch entry.Kind {
	case "content", "listing", packageListingKind, "exists":
		if !local(entry.Path) {
			return "", fmt.Errorf("a tree entry %q isn't inside the tree", entry.Path)
		}
		return treeValue(root, entry.Kind, entry.Path), nil
	case "link":
		// A symbolic link in the tree, read on the way to what it names: valued by where it points.
		if !local(entry.Path) {
			return "", fmt.Errorf("a tree entry %q isn't inside the tree", entry.Path)
		}
		path := filepath.Join(root, filepath.FromSlash(entry.Path))
		target, readLinkError := os.Readlink(path)
		if readLinkError != nil || !Tracked(root, path, false) {
			return treeValue(root, "exists", entry.Path), nil
		}
		return "link " + target, nil
	case nodeInstallKind:
		if !local(entry.Path) {
			return "", fmt.Errorf("a node install %q isn't inside the tree", entry.Path)
		}
		return treeValue(root, nodeInstallKind, entry.Path), nil
	case moduleEntryKind, moduleGraphEntryKind:
		// A Go module's or its graph's entry, by what the tree's go.mod, go.work and sum files say of it (#xywf356).
		return treeValue(root, entry.Kind, entry.Path), nil
	case "above":
		return existence(filepath.Join(root, filepath.FromSlash(entry.Path))), nil
	case "above cache":
		// Relative to the build cache, where the product is read once Loom copies what this process wrote into it, so
		// a product built in an output directory of its own keys as one built in the cache.
		places := location.ReadPlaces(cache)
		return existence(filepath.Join(places[len(places)-1], filepath.FromSlash(entry.Path))), nil
	case "absolute":
		if !filepath.IsAbs(entry.Path) {
			return "", fmt.Errorf("an absolute entry %q isn't an absolute path", entry.Path)
		}
		return existence(entry.Path), nil
	case "home":
		home, homeDirectoryError := os.UserHomeDir()
		if homeDirectoryError != nil {
			return "no home: " + homeDirectoryError.Error(), nil
		}
		return existence(filepath.Join(home, filepath.FromSlash(strings.TrimPrefix(entry.Path, "~/")))), nil
	case "tool":
		tools, toolsRootError := toolsRoot()
		if toolsRootError != nil {
			return "", toolsRootError
		}
		return Tool(filepath.Join(tools, filepath.FromSlash(entry.Path)), "--version"), nil
	case "toolset":
		// A tools directory read but never run (a sysroot, a resource directory): named by the release it resolves to.
		tools, toolsRootError := toolsRoot()
		if toolsRootError != nil {
			return "", toolsRootError
		}
		if real := resolved(filepath.Join(tools, entry.Path)); real != "" {
			return filepath.Base(real), nil
		}
		return "absent", nil
	case "go":
		return Tool("go", "version"), nil
	case "system":
		if !filepath.IsAbs(entry.Path) {
			return "", fmt.Errorf("a system entry %q isn't an absolute path", entry.Path)
		}
		return systemEntryValue(entry.Path)
	case "system directory":
		if !filepath.IsAbs(entry.Path) {
			return "", fmt.Errorf("a system directory entry %q isn't an absolute path", entry.Path)
		}
		return existence(entry.Path), nil
	case "settings":
		return binarySettings(), nil
	case "filesystem":
		if entry.Path != "case" {
			return "", fmt.Errorf("a file system entry %q names nothing a machine answers", entry.Path)
		}
		return caseSensitivity(), nil
	}
	return "", fmt.Errorf("a read set entry of unknown kind %q", entry.Kind)
}

// settledTree holds each tree entry's value while Settle runs, by root, kind and path. Settle values every product it
// settles and every product each one reads, each in a pass of its own, so a family of products that read one another
// and the same directories valued each listing again in every pass (home-5's dry run, Oct 11: css's PostCSS answers,
// up to 40 sibling products and 3,047 listings each, settled for over 20 minutes). The tree is the same from Settle's
// start to its end, or every build is refused (TreeState), so a value read once holds for all of it. Nil outside
// Settle and Find: a builder, or a test that changes the tree between lookups, values afresh.
var settledTree atomic.Pointer[sync.Map]

// readTree holds each tree entry's value for the life of a process whose tree can't change under it (heldForLife), as
// settledTree does for Settle's: a test that looks up several products valued every entry of each one's read set again
// (#szswjtc: TypeScript's readproofs, 8 to 27 s a hit on a loaded Workshop). It is its own map, so Settle and Find,
// which set settledTree and clear it as they end, never drop what such a process holds.
var readTree sync.Map

// readMode is ADAMIC_BUILD_CACHE=read, a runner's process: it reads products and never builds them, over a source
// that never changes under it.
func readMode() bool {
	return os.Getenv("ADAMIC_BUILD_CACHE") == "read"
}

// heldForLife says whether what this process values of the tree at root, and each product it finds there, holds for
// its life: in read mode, whose source never changes under it; under a trace, whose tree is the same from the run's
// start to its end or every build of the run is refused (TreeState before and after, and any write into the tree,
// Settle); and over an unpacked source (unpackedSource), which Loom assembles once from the tree's chunks and nothing
// changes after. A traced process that looked up each product afresh valued the whole chain each one reads every time:
// css's PostCSS answers read the products their process read before them, about 30 siblings each, so one hit valued
// 163,866 entries under strace and took 62 to 182 s, and a shard of 49 never finished inside the 14-minute bound (lap
// 3,
// #47ykkmr). Loom's key check runs a package's product tests over an unpacked source untraced and not in read mode, and
// css's ran into its 10-minute timeout the same way (lap 4, #y7c0t4q).
func heldForLife(root string) bool {
	return readMode() || traceDirectory() != "" || unpackedSource(root)
}

// unpackedSources holds, by root, whether a root is an unpacked source.
var unpackedSources sync.Map

// unpackedSource says whether root is a source Loom unpacked: no .git, and git's answers in its .tracked manifest
// (manifestListing), as a runner's source and the key check's stand-in for one are. Looking is keying, as Tracked's
// look at .git is: no read set may hold .git or the manifest.
func unpackedSource(root string) bool {
	if found, ok := unpackedSources.Load(root); ok {
		unpacked, isBool := found.(bool)
		if !isBool {
			// Invariant: unpackedSource is unpackedSources' only writer, and it stores whether root is unpacked.
			panic(fmt.Sprintf("unpackedSources holds %T for %s", found, root))
		}
		return unpacked
	}
	unpacked := false
	keying(func() {
		_, gitError := statGit(filepath.Join(root, ".git"))
		info, manifestError := os.Stat(filepath.Join(root, trackedManifestDirectory, "files"))
		unpacked = gitError != nil && manifestError == nil && info.Mode().IsRegular()
	})
	unpackedSources.Store(root, unpacked)
	return unpacked
}

// treeValuesRead counts the tree values this process read rather than held: a test asks it.
var treeValuesRead atomic.Int64

// productDigests holds each product directory's digest once a process has it: a key's bytes never change.
var productDigests sync.Map

// productDigest is a product's bytes as one value: each file under directory by its path, kind, executable bit and
// content (a link by where it points), kept beside it as <directory>.digest so each machine hashes a product once. A
// directory reached through a link is valued by what it links to (ProductRoot). The digest is read beside the product
// in the output directory, then in the build cache, and kept in the output directory (location.ReadPlaces).
func productDigest(directory string) (string, error) {
	if value, ok := productDigests.Load(directory); ok {
		digest, isString := value.(string)
		if !isString {
			// Invariant: productDigest is productDigests' only writer, and it stores a digest's hex.
			panic(fmt.Sprintf("productDigests holds %T for %s", value, directory))
		}
		return digest, nil
	}
	places := location.ReadPlaces(directory + ".digest")
	for _, kept := range places {
		if content, readError := os.ReadFile(kept); readError == nil && len(content) == 64 {
			productDigests.Store(directory, string(content))
			return string(content), nil
		}
	}
	root, productRootError := ProductRoot(directory)
	if productRootError != nil {
		return "", fmt.Errorf("digest of product %s: %w", filepath.Base(directory), productRootError)
	}
	hash := sha256.New()
	walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativePathError := filepath.Rel(root, path)
		if relativePathError != nil {
			return relativePathError
		}
		relative = filepath.ToSlash(relative)
		info, infoError := entry.Info()
		if infoError != nil {
			return infoError
		}
		switch {
		case entry.IsDir():
			fmt.Fprintf(hash, "directory %q\n", relative)
		case info.Mode()&fs.ModeSymlink != 0:
			target, readLinkError := os.Readlink(path)
			if readLinkError != nil {
				return readLinkError
			}
			fmt.Fprintf(hash, "link %q %q\n", relative, target)
		case info.Mode().IsRegular():
			content, readError := os.ReadFile(path)
			if readError != nil {
				return readError
			}
			sum := sha256.Sum256(content)
			fmt.Fprintf(hash, "file %q %t %x\n", relative, executableAsGit(info), sum)
		default:
			fmt.Fprintf(hash, "other %q %s\n", relative, info.Mode().Type())
		}
		return nil
	})
	if walkError != nil {
		return "", fmt.Errorf("digest of product %s: %w", filepath.Base(directory), walkError)
	}
	value := hex.EncodeToString(hash.Sum(nil))
	productDigests.Store(directory, value)
	// Kept where this process writes, through a temporary file whose name starts with a dot, as every scratch name in
	// the cache does, so nothing copying the output directory takes it for a digest. Keeping it is a convenience: a
	// failure to is no error, and find mode, which writes nothing, never keeps one.
	if location.FindOnly() {
		return value, nil
	}
	kept := places[0]
	if kept != directory+".digest" {
		if createDirectoryError := os.MkdirAll(filepath.Dir(kept), 0o755); createDirectoryError != nil {
			return value, nil
		}
	}
	if temporary, temporaryFileError := os.CreateTemp(filepath.Dir(kept), ".digest-*"); temporaryFileError == nil {
		_, writeError := temporary.WriteString(value)
		if closeError := temporary.Close(); writeError != nil ||
			closeError != nil ||
			os.Rename(temporary.Name(), kept) != nil {
			// Ignored: keeping the digest is a convenience, and the temporary file's dotted name is one no reader
			// takes for a digest.
			os.Remove(temporary.Name())
		}
	}
	return value, nil
}

// treeValue is a tree path as the tree carries it: a path git doesn't track (in a checkout; an unpacked source tracks
// everything) reads as absent, so a checkout's leftovers and an unpacked source of it value the same.
func treeValue(root, kind, name string) string {
	held := settledTree.Load()
	if heldForLife(root) {
		held = &readTree
	}
	if held == nil {
		return readTreeValue(root, kind, name)
	}
	key := root + "\x00" + kind + "\x00" + name
	if value, ok := held.Load(key); ok {
		kept, isString := value.(string)
		if !isString {
			// Invariant: treeValue is the only writer of the maps it holds values in, and it stores a value's text.
			panic(fmt.Sprintf("a held tree value for %s is a %T", name, value))
		}
		return kept
	}
	value := readTreeValue(root, kind, name)
	held.Store(key, value)
	return value
}

func readTreeValue(root, kind, name string) string {
	treeValuesRead.Add(1)
	switch kind {
	case nodeInstallKind:
		return nodeInstallValue(filepath.Join(root, filepath.FromSlash(name), "node_modules"))
	case moduleEntryKind, moduleGraphEntryKind:
		return moduleTreeValue(root, kind, name)
	}
	path := filepath.Join(root, filepath.FromSlash(name))
	info, statError := os.Stat(path)
	if statError != nil || name != "." && !Tracked(root, path, info.IsDir()) {
		return "absent"
	}
	switch {
	case info.IsDir() && kind != "exists":
		// A recipe's package listing names the directory's non-test Go source files alone (packageListingKind); every
		// other listing names every tracked name.
		return "directory " + listing(root, path, kind == packageListingKind)
	case info.IsDir():
		return "directory"
	case kind == "content" && info.Mode().IsRegular():
		return fileValue(root, path, info)
	case info.Mode().IsRegular():
		return fmt.Sprintf("file %t", executableAsGit(info))
	}
	return "other " + info.Mode().Type().String()
}

// nodeInstallValue is an installed node_modules at top as its manifest names it: each file's path, sha256 and
// executable bit, and each link's target, sorted, hashed whole (#qx8fkaf). It's what's there, not what the lockfile
// meant, so any byte npm made, any platform or install script that made another, and a file no lockfile names each move
// it. A tree holds Loom's copy of the install and a runner the chunk it unpacked, the same entries, so the two value
// alike at any checkout path, and no file the install holds stands in for its bytes.
func nodeInstallValue(top string) string {
	// installed is top as its links resolve, or top itself when they don't.
	installed := top
	if real, resolveSymlinksError := filepath.EvalSymlinks(top); resolveSymlinksError == nil {
		installed = real
	}
	var lines []string
	walkError := filepath.WalkDir(installed, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil || path == installed {
			return pathError
		}
		relative := filepath.ToSlash(strings.TrimPrefix(path, installed+string(filepath.Separator)))
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			target, readLinkError := os.Readlink(path)
			if readLinkError != nil {
				return readLinkError
			}
			lines = append(lines, "link "+relative+" "+target)
		case entry.Type().IsRegular():
			info, infoError := entry.Info()
			if infoError != nil {
				return infoError
			}
			content, readError := os.ReadFile(path)
			if readError != nil {
				return readError
			}
			lines = append(lines, fmt.Sprintf("file %s %x %t", relative, sha256.Sum256(content), executableAsGit(info)))
		}
		return nil
	})
	switch {
	case errors.Is(walkError, fs.ErrNotExist):
		return "absent"
	case walkError != nil:
		return "unreadable: " + walkError.Error()
	}
	sort.Strings(lines)
	return fmt.Sprintf("install %x", sha256.Sum256([]byte(strings.Join(lines, "\n"))))
}

// fileValue is a file's content entry in a read set: gitValue, or why the file couldn't be read.
func fileValue(root, path string, info fs.FileInfo) string {
	value, gitValueError := gitValue(root, path, info)
	if gitValueError != nil {
		return "unreadable: " + gitValueError.Error()
	}
	return "file " + value
}

// gitValue is a regular file's content as git names it: whether it is executable, and its blob id. A checkout's clean
// file is valued by the id its index holds, unread, so keying tens of thousands of files costs git's stat pass, not a
// hash of each, and an unpacked source's file by the id its manifest's listing holds; a dirty one, one changed since
// git was asked or the listing was written, or a file in a tree with neither git nor a manifest is hashed as git hashes
// a blob, so a checkout and an unpacked source of it value the same. A read set's content entry (fileValue) and a
// declared file (hashPath) are both valued here.
func gitValue(root, path string, info fs.FileInfo) (string, error) {
	object, length, clean := cleanObject(root, path, info)
	if clean {
		return fmt.Sprintf("%t %s", object.mode == "100755", object.id), nil
	}
	content, readError := os.ReadFile(path)
	if readError != nil {
		return "", readError
	}
	return fmt.Sprintf("%t %s", executableAsGit(info), blobId(content, length)), nil
}

// executableAsGit is whether a file is executable as git records it: by its owner's bit alone. git's index holds
// 100755 when the owner may execute a file, whatever its group and others may (cohere's git_tree holds the same
// rule, and go/tests/helpers/tracked's checkout check), so a clean file valued by its index entry and the same file
// hashed, in gitValue, agree, as every other value build_cache gives a file's executable bit does (#kp7mx3z).
func executableAsGit(info fs.FileInfo) bool {
	return info.Mode().Perm()&0o100 != 0
}

// cleanObject is the index's object for a file whose working copy git found clean, unchanged since: modified, or its
// inode changed, a second before git was asked or later, it is hashed instead (git's own racy-clean margin covers what
// came before). In an unpacked source it is the manifest's object, under the same margin before the listing was
// written. The inode's change time (ctime) is asked as well as the modification time because a test can edit a tracked
// file and set its modification time back (os.Chtimes), which a modification time alone reads as unchanged, and
// nothing but the clock sets a ctime: the edit and the Chtimes each set it to now (Operations' scout, #szswjtc). A
// file whose ctime can't be read is hashed.
func cleanObject(root, name string, info fs.FileInfo) (gitObject, int, bool) {
	for at := filepath.Dir(name); inside(root, at) || at == root; at = filepath.Dir(at) {
		files := repositoryAt(at)
		if files == nil {
			if at == root {
				break
			}
			continue
		}
		length := 40
		for _, any := range files.objects {
			length = len(any.id)
			break
		}
		relative, relativePathError := filepath.Rel(at, name)
		if relativePathError != nil || files.all {
			return gitObject{}, length, false
		}
		relative = filepath.ToSlash(relative)
		object, ok := files.objects[relative]
		margin := files.taken.Add(-time.Second)
		changed, known := changeTime(info)
		// git is asked whether the file differs from the index last, so a file hashed for another reason is never
		// asked.
		if !ok ||
			!strings.HasPrefix(object.mode, "100") ||
			!info.ModTime().Before(margin) ||
			!known ||
			!changed.Before(margin) ||
			files.dirtyOf(relative) {
			return gitObject{}, length, false
		}
		return object, length, true
	}
	return gitObject{}, 40, false
}

// blobId is git's id of a blob: sha1 (or sha256, for a repository whose ids are 64 long) of "blob <size>\x00" and
// the content.
func blobId(content []byte, length int) string {
	header := fmt.Sprintf("blob %d\x00", len(content))
	if length == 64 {
		sum := sha256.Sum256(append([]byte(header), content...))
		return hex.EncodeToString(sum[:])
	}
	sum := sha1.Sum(append([]byte(header), content...))
	return hex.EncodeToString(sum[:])
}

// packageSourceExtensions are the extensions go/build takes as a package's source files: .go, and every one its
// fileListForExt files (C, C++, headers, assembly, Objective-C, Fortran, `SWIG`, syso). They're case-sensitive, as
// go/build matches them, so .S is assembly and .C is nothing. A package listing names only these, since go/build reads
// no other name of the directory into the package: a name it doesn't take changes what compiles only through an embed
// pattern or a cgo include path into a subdirectory, whose packages keep the whole listing (recipeEntries), through a
// go.mod, which packageSource names by itself, or through a quoted #include of another extension, which
// TestNoTrackedIncludeNamesAFileAPackageListingLeavesOut keeps out of the tree.
var packageSourceExtensions = []string{
	".go",
	".c",
	".cc",
	".cpp",
	".cxx",
	".h",
	".hh",
	".hpp",
	".hxx",
	".s",
	".S",
	".sx",
	".syso",
	".m",
	".f",
	".F",
	".for",
	".f90",
	".swig",
	".swigcxx",
}

// listing is a directory's tracked entries, by name and kind, sorted; .git never counts. Every tracked name counts, a
// directory's with a trailing "/", unless sources: then only a regular file whose extension go/build takes
// (packageSourceExtensions), and never one whose name ends _test.go, or a go.mod counts (packageSource), so a
// subdirectory, a test file and a file go
// never compiles (a markdown file, testdata/) are left out. A package listing (packageListingKind) is the sources one.
func listing(root, directory string, sources bool) string {
	entries, readDirectoryError := os.ReadDir(directory)
	if readDirectoryError != nil {
		return "unreadable: " + readDirectoryError.Error()
	}
	var names []string
	for _, entry := range entries {
		path := filepath.Join(directory, entry.Name())
		info, statError := os.Stat(path)
		isDirectory := statError == nil && info.IsDir()
		if entry.Name() == ".git" ||
			sources && !packageSource(entry.Name(), info, statError) ||
			!Tracked(root, path, isDirectory) {
			continue
		}
		suffix := ""
		if isDirectory {
			suffix = "/"
		}
		names = append(names, entry.Name()+suffix)
	}
	sort.Strings(names)
	sum := sha256.Sum256([]byte(strings.Join(names, "\n")))
	return hex.EncodeToString(sum[:])
}

// packageSource says whether name, stat'ed as info (or failing to, statErr), is a file a package listing names: a
// regular file, reached through a link or not, whose extension go/build takes as a package's source, and no test file,
// or one named go.mod. A go.mod added to a linked package's directory makes the directory a module of its own, so go
// list would load another package there, or none, and a read set isn't recomputed on a later tree: the listing is all
// that sees it.
func packageSource(name string, info fs.FileInfo, statError error) bool {
	if statError != nil || !info.Mode().IsRegular() {
		return false
	}
	return name == "go.mod" ||
		slices.Contains(packageSourceExtensions, filepath.Ext(name)) && !strings.HasSuffix(name, "_test.go")
}

func local(name string) bool {
	return !filepath.IsAbs(name) && name != ".." && !strings.HasPrefix(name, "../")
}

// existence is whether a path outside the tree exists and as what, never its content.
func existence(path string) string {
	info, statError := os.Stat(path)
	switch {
	case statError != nil:
		return "absent"
	case info.IsDir():
		return "directory"
	case info.Mode().IsRegular():
		return fmt.Sprintf("file %t", executableAsGit(info))
	}
	return "other " + info.Mode().Type().String()
}

// caseSensitivity is the file system's answer to osvfs's probe, asked as osvfs asks it: whether this process's own
// executable exists with every letter's case swapped.
func caseSensitivity() string {
	executable, executableError := os.Executable()
	if executableError != nil {
		return "unknown: " + executableError.Error()
	}
	swapped := swapCase(executable)
	switch _, statError := os.Stat(swapped); {
	case swapped == executable:
		return "unknown: its executable's path has no letters"
	case statError == nil:
		return "insensitive"
	case errors.Is(statError, fs.ErrNotExist):
		return "sensitive"
	default:
		return "unknown: " + statError.Error()
	}
}

// toolsRoot is where Workshop's tools live: ADAMIC_TOOLS, or ~/adamic-tools. A tool entry names a path under it, so
// the same tools under another home value the same. In a sandbox (ADAMIC_SANDBOX=1) it is ADAMIC_TOOLS or an error:
// a tool entry never resolves under a home the sandbox didn't declare.
func toolsRoot() (string, error) {
	if directory := os.Getenv("ADAMIC_TOOLS"); directory != "" {
		return directory, nil
	}
	if toolchain.Sandboxed() {
		return "", errors.New("ADAMIC_SANDBOX=1 finds tools only where ADAMIC_TOOLS says, and ADAMIC_TOOLS is unset")
	}
	home, homeDirectoryError := os.UserHomeDir()
	if homeDirectoryError != nil {
		return "/opt/adamic-tools", nil
	}
	return filepath.Join(home, "adamic-tools"), nil
}

// found is a product looked up by its read sets: the key and directory of the first set (newest first) whose key
// names a product in the cache, or why none did, and the keys each set gave (for the store to try). With the product,
// its upstreams: every product the set that found it reads, through their sets in turn; with each key, the same for
// the set that gave it (keyUpstreams). With each, the set that gave it as it values on this tree, when it stored
// another key (refound, keyRefound): the set the caller re-records once it has the product (rerecord).
type found struct {
	key, directory, why string
	keys                []string
	upstreams           []upstream
	keyUpstreams        [][]upstream
	refound             *readSet
	keyRefound          []*readSet
}

// An upstream is a product a found product's set reads, by name key and the directory this process found it in. A run
// that finds a product journals its upstreams as found too, so it names every product its lookup valued: a runner
// values the same set and needs each one's read set and product (#mmpt615, 2e95d29e's void: typescript_printer's mutant
// corpora were found whole, their Go oracle was never named, and no runner could value them).
type upstream struct {
	nameKey, directory string
}

// setUpstreams is the upstreams of set, which evaluate valued already on this pass (known), each once, in its entries'
// order, each followed by its own.
func setUpstreams(root, cache string, set readSet, depth int, known productMemo) []upstream {
	var all []upstream
	seen := map[string]bool{}
	for _, entry := range set.Entries {
		if entry.Kind != "product" && entry.Kind != productKeyKind {
			continue
		}
		read, entryProductError := entryProduct(root, cache, entry, depth+1, known)
		if entryProductError != nil || read.directory == "" {
			continue
		}
		for _, one := range append([]upstream{{nameKey: entry.Path, directory: read.directory}}, read.upstreams...) {
			if !seen[one.nameKey] {
				seen[one.nameKey] = true
				all = append(all, one)
			}
		}
	}
	return all
}

// journalFound journals the product nameKey (name, when known) as found in directory, and each of its upstreams.
func journalFound(nameKey, name, directory string, upstreams []upstream) {
	journal(journalEntry{Event: "found", NameKey: nameKey, Name: name, Directory: directory})
	for _, one := range upstreams {
		journal(journalEntry{Event: "found", NameKey: one.nameKey, Directory: one.directory})
	}
}

// A productMemo holds each product one pass has looked up, by name key (Home's dry run, Oct 11: nine traces settled for
// over two hours, each product read valuing every product it reads again, for every reader, ten deep). A pass is one
// top-level productFor or evaluate, over one tree and one cache, so no answer outlives what it was given; a read-mode
// process keeps what it found for its life besides (readProducts).
type productMemo map[string]*productLookup

// readProducts holds each product a process whose tree can't change under it (heldForLife) has found, by root, cache
// and name key, so a test that looks up several products, or one product many times, values each one's read set once
// (#szswjtc, #47ykkmr). Only a found product is held: its tree never changes under the process and its directory is
// never taken away, so the set that found it still finds it. A missing one is looked up again, since a product that
// arrives later is found. What a traced build reads is never changed by it: a lookup is keying, which no read set takes
// (trace.go).
var readProducts sync.Map

// productsLookedUp counts the products this process looked up by their read sets rather than held: a test asks it.
var productsLookedUp atomic.Int64

// A productLookup is one product's answer in a pass; done is false while it is still being looked up, so meeting it
// again then is a cycle. The pass's entry under readComponents holds its components instead of an answer, and the one
// under fallbackWalks how many sets the pass's fallbacks evaluated (walked) and whether the bound was said (done).
type productLookup struct {
	done        bool
	result      found
	lookupError error
	components  map[string]string
	walked      int
}

// freshLookups, a key in a productMemo, makes its pass look up every product afresh, never through readProducts or into
// it: what Settle values as it records is valued against the sets it has just recorded, where a product held earlier in
// the process was found by a set that may no longer be its newest (#p80h8e6). No name key is the empty string.
const freshLookups = ""

// freshMemo is a pass that looks up afresh (freshLookups) with nameKey's own lookup under way, as recordUnion values a
// set it's about to record: a set that reaches nameKey again is a cycle.
func freshMemo(nameKey string) productMemo {
	return productMemo{freshLookups: &productLookup{done: true}, nameKey: &productLookup{}}
}

// readComponents, a key in a productMemo, holds the strongly connected component of each name key its pass has walked
// through recorded sets (walkComponents), by the name key that roots it. Whether a recorded set may be used is a
// property of the recorded files alone, never of the order a pass looked products up in (#kfjqsnh): 0ac52080's
// markdown-list-layout-lowered and its canary each recorded a set reading the other, and lowered looked up alone took
// its plain set while lowered looked up after the canary took the one reading it, so a runner and the tree disagreed
// and a key moved. Sets that read each other are a fixpoint with two answers, so a set reading a product in its own
// product's component is never used. No name key is a NUL.
const readComponents = "\x00"

// componentsFor is the component of each name key its pass has walked, nameKey and everything it reaches among them.
//
// Mutates: known is the pass's memo, which holds the pass's components for every later lookup of it.
func componentsFor(cache, nameKey string, known productMemo) map[string]string {
	held, ok := known[readComponents]
	if !ok {
		held = &productLookup{done: true, components: map[string]string{}}
		known[readComponents] = held
	}
	walkComponents(cache, nameKey, held.components)
	return held.components
}

// walkComponents gives every name key start reaches through recorded sets its strongly connected component in
// components, by Tarjan's algorithm, each name key's file read once. A name key an earlier walk of the pass gave one is
// finished: everything it reaches was walked with it, so its component is whole. A component holding anything start
// reaches is reached from start whole, so what start's walk gives it never depends on what else the pass walked.
//
// Mutates: components is what the walk gives each name key, which its caller holds for the whole pass.
func walkComponents(cache, start string, components map[string]string) {
	if _, done := components[start]; done {
		return
	}
	// A visit is a name key the walk is under: what it reads, and the next of them to follow.
	type visit struct {
		nameKey string
		edges   []string
		next    int
	}
	order, lowest := map[string]int{}, map[string]int{}
	var path []visit
	var stack []string
	enter := func(nameKey string) {
		order[nameKey], lowest[nameKey] = len(order), len(order)
		stack = append(stack, nameKey)
		path = append(path, visit{nameKey: nameKey, edges: productEdges(cache, nameKey)})
	}
	enter(start)
	for len(path) > 0 {
		top := &path[len(path)-1]
		if top.next < len(top.edges) {
			next := top.edges[top.next]
			top.next++
			if _, done := components[next]; done {
				continue
			}
			if _, entered := order[next]; entered {
				// Entered and not yet given a component is still on the stack: a way back to a name key the walk is
				// under.
				lowest[top.nameKey] = min(lowest[top.nameKey], order[next])
				continue
			}
			enter(next)
			continue
		}
		finished := top.nameKey
		path = path[:len(path)-1]
		if len(path) > 0 {
			parent := path[len(path)-1].nameKey
			lowest[parent] = min(lowest[parent], lowest[finished])
		}
		if lowest[finished] != order[finished] {
			continue
		}
		for {
			member := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			components[member] = finished
			if member == finished {
				break
			}
		}
	}
}

// productEdges is every product any of nameKey's recorded sets reads, by name key, each once. A file that can't be read
// gives none, since what it reads is unknown: the cycle check of a lookup under way (productFor) guards that part.
func productEdges(cache, nameKey string) []string {
	edges, recordedEdgesError := recordedEdges(cache, nameKey)
	if recordedEdgesError != nil {
		return nil
	}
	return edges
}

// recordedEdges is productEdges, or the error that read nameKey's file: one that isn't there, or is another version's,
// reads as no sets and gives none (readsAt), and one that can't be read or doesn't decode is the error, never none.
func recordedEdges(cache, nameKey string) ([]string, error) {
	file, loadReadsError := loadReads(cache, nameKey)
	if loadReadsError != nil {
		return nil, loadReadsError
	}
	var edges []string
	seen := map[string]bool{}
	for _, set := range file.Sets {
		for _, entry := range set.Entries {
			if (entry.Kind == "product" || entry.Kind == productKeyKind) && !seen[entry.Path] {
				seen[entry.Path] = true
				edges = append(edges, entry.Path)
			}
		}
	}
	return edges, nil
}

// readsBackTo says how from reaches nameKey through recorded sets, from itself included, "" when it doesn't: a set of
// nameKey reading from would put the two in one component, so no lookup would ever use it (readComponents), and
// recordUnion refuses it. A reached file that can't be read or doesn't decode (recordedEdges' error) could hold the
// edge that closes the ring, so it reads as reaching back, named: the check fails closed (Node's must on #egjbcre).
// Loom's copy-in walks the cache's files the same way, case for case (its builder.readsBackTo): a file not there, or
// another version's, gives no edges; one that can't be read, or is garbled, reaches back.
func readsBackTo(cache, from, nameKey string) string {
	seen := map[string]bool{from: true}
	next := []string{from}
	for len(next) > 0 {
		at := next[len(next)-1]
		next = next[:len(next)-1]
		if at == nameKey {
			return "which reads it back through recorded sets, a cycle no key can value"
		}
		edges, recordedEdgesError := recordedEdges(cache, at)
		if recordedEdgesError != nil {
			return fmt.Sprintf(
				"which reaches product %s, whose read sets can't be read (%v), so it may read it back: refused as a cycle no key could value",
				at[:min(12, len(at))],
				recordedEdgesError,
			)
		}
		for _, edge := range edges {
			if !seen[edge] {
				seen[edge] = true
				next = append(next, edge)
			}
		}
	}
	return ""
}

// readBack is the first product set reads that is in nameKey's component (components), so reads nameKey back through
// recorded sets, itself included: "" when set reads none.
func readBack(set readSet, nameKey string, components map[string]string) string {
	own, ok := components[nameKey]
	if !ok {
		return ""
	}
	for _, entry := range set.Entries {
		if entry.Kind != "product" && entry.Kind != productKeyKind {
			continue
		}
		if component, ok := components[entry.Path]; ok && component == own {
			return entry.Path
		}
	}
	return ""
}

// productFor is the product nameKey names on the tree at root, once per pass (known: nil starts one). A product read
// while it is still being looked up reads itself through others, a cycle no key can value, and fails at once rather
// than at depth 16 down every branch.
func productFor(root, cache, nameKey string, depth int, known productMemo) (found, error) {
	_, fresh := known[freshLookups]
	held := heldForLife(root) && !fresh
	// By every directory the lookup reads, so a process that reads a build cache through an output directory of its own
	// and one that reads it alone never share an answer.
	heldKey := root + "\x00" + strings.Join(location.ReadPlaces(cache), "\x00") + "\x00" + nameKey
	if held {
		if result, ok := readProducts.Load(heldKey); ok {
			product, isFound := result.(found)
			if !isFound {
				// Invariant: productFor is readProducts' only writer, and it stores a found product.
				panic(fmt.Sprintf("readProducts holds %T for %s", result, nameKey))
			}
			return product, nil
		}
	}
	// memo is the pass's memo, a new pass's when known is nil.
	memo := known
	if memo == nil {
		memo = productMemo{}
	}
	if lookup, seen := memo[nameKey]; seen {
		if !lookup.done {
			return found{}, fmt.Errorf("products read each other in a cycle at %s", nameKey[:min(12, len(nameKey))])
		}
		return lookup.result, lookup.lookupError
	}
	lookup := &productLookup{}
	memo[nameKey] = lookup
	lookup.result, lookup.lookupError = lookupProduct(root, cache, nameKey, depth, memo)
	lookup.done = true
	if held && lookup.lookupError == nil && lookup.result.directory != "" {
		readProducts.Store(heldKey, lookup.result)
	}
	return lookup.result, lookup.lookupError
}

// noReadSets is a lookup's why for a name key the cache holds no read set for.
const noReadSets = "no traced build has recorded what it reads"

func lookupProduct(root, cache, nameKey string, depth int, known productMemo) (found, error) {
	productsLookedUp.Add(1)
	// A resolved unit's lookups read the map its runner laid, never the read sets (resolved.go).
	if products, resolved, resolvedProductsError := resolvedProducts(); resolved {
		return resolvedLookup(cache, nameKey, products, resolvedProductsError), nil
	}
	file, loadReadsError := loadReads(cache, nameKey)
	if loadReadsError != nil {
		return found{}, loadReadsError
	}
	if len(file.Sets) == 0 {
		return found{why: noReadSets}, nil
	}
	components := componentsFor(cache, nameKey, known)
	var result found
	var newest evaluation
	for index, set := range file.Sets {
		if why := refusedSet(set, nameKey, components); why != "" {
			if index == 0 {
				result.why = why
			}
			continue
		}
		evaluated, evaluateError := evaluate(root, cache, nameKey, set, depth, known)
		if evaluateError != nil {
			if index == 0 {
				result.why = evaluateError.Error()
			}
			continue
		}
		if index == 0 {
			newest = evaluated
		}
		upstreams := setUpstreams(root, cache, set, depth, known)
		refound := revalued(set, evaluated)
		result.keys, result.keyUpstreams = append(result.keys, evaluated.key), append(result.keyUpstreams, upstreams)
		result.keyRefound = append(result.keyRefound, refound)
		// In the output directory first, then in the build cache: the product is wherever it was found.
		if directory, ok := existingPlace(filepath.Join(cache, evaluated.key)); ok {
			result.key, result.directory = evaluated.key, directory
			result.upstreams, result.refound = upstreams, refound
			return result, nil
		}
	}
	if result.why == "" {
		result.why = changed(file.Sets[0], newest)
	}
	return result, nil
}

// refusedSet is why no lookup uses set, one of nameKey's, "" when one may: a lean set while lean keys are off, or one
// reading a product in nameKey's own component, which is never used, as a set whose evaluation fails isn't, whatever
// the pass looked up first (readComponents). entryProduct asks it as lookupProduct does, so a reader is never valued
// through a set the lookup refuses (#xjqwsad).
func refusedSet(set readSet, nameKey string, components map[string]string) string {
	if set.Lean && leanKeysOff() {
		return "lean keys are off (ADAMIC_BUILD_LEAN=off), so its newest read set, keyed by the lean recipe, isn't matched"
	}
	if back := readBack(set, nameKey, components); back != "" {
		return fmt.Sprintf(
			"it reads product %s, which reads it back through recorded sets, a cycle no key can value",
			back[:min(12, len(back))],
		)
	}
	return ""
}

// revalued is set as it values on this tree (evaluated), under the key it gave, when that isn't the key it stored: the
// set to record again if it finds or fetches a product there. Nil when it gave its own key, and in read mode, which
// never writes the cache's read sets.
func revalued(set readSet, evaluated evaluation) *readSet {
	if set.Key == evaluated.key || readMode() {
		return nil
	}
	again := readSet{
		Recorded: now(),
		Key:      evaluated.key,
		Trace:    set.Trace,
		Drift:    set.Drift,
		Entries:  make([]readEntry, len(set.Entries)),
	}
	for index, entry := range set.Entries {
		again.Entries[index] = readEntry{Kind: entry.Kind, Path: entry.Path, Value: shortValue(evaluated.values[index])}
	}
	return &again
}

// rerecorded holds each name key and key this process has recorded again (rerecord), so a product looked up many times
// writes its file once.
var rerecorded sync.Map

// rerecord records again, first among nameKey's sets, the set that found or fetched its product under a key it didn't
// store (#xaz1487, system_adamic's yes on #2dkn3fb): each set stores what it valued to when it was recorded, so a
// product found by one that values otherwise now sits under a key no set in the file names, and once newer sets push
// that set past the file's keptSets, nothing finds the product any more. A failure to write is noted and never fails
// the lookup.
func rerecord(cache, nameKey, name string, set *readSet) {
	if set == nil {
		return
	}
	if _, done := rerecorded.LoadOrStore(cache+"\x00"+nameKey+"\x00"+set.Key, true); done {
		return
	}
	if recordReadsError := recordReads(cache, nameKey, name, *set); recordReadsError != nil {
		note(
			"reads %s %s: recording the set that found %s again: %v",
			name,
			nameKey[:min(12, len(nameKey))],
			set.Key[:12],
			recordReadsError,
		)
	}
}

// differing is the entries of a set whose values on this tree differ from the ones it recorded.
func differing(set readSet, now evaluation) []string {
	var differ []string
	for index, entry := range set.Entries {
		if index >= len(now.values) || entry.Value == "" || shortValue(now.values[index]) != entry.Value {
			differ = append(differ, entry.Kind+" "+entry.Path)
		}
	}
	return differ
}

// changed names the entries of a set whose values on this tree differ from the ones it recorded: how many of each
// kind, then the first 8 by kind and path. The counts are every entry's, so a reader of the miss sees the kind of the
// ones past the eighth too: Loom's judge voids a miss as the box's only when every differing entry is a system file,
// and an unnamed tree file must not hide behind eight named system ones (Judge, #m5z9d6q). The shape is
// "N of M entries it read differ from its newest traced build (by kind: content 2, system 18): <entries>[, and K
// more]", kinds in byte order, each named as readEntry's Kind is.
func changed(set readSet, now evaluation) string {
	differ := differing(set, now)
	if len(differ) == 0 {
		return fmt.Sprintf(
			"its newest read set (%d entries) values as recorded, but no product is cached under %s",
			len(set.Entries),
			now.key[:min(12, len(now.key))],
		)
	}
	counts := map[string]int{}
	for _, entry := range differ {
		kind, _, _ := strings.Cut(entry, " ")
		counts[kind]++
	}
	var kinds []string
	for _, kind := range slices.Sorted(maps.Keys(counts)) {
		kinds = append(kinds, fmt.Sprintf("%s %d", kind, counts[kind]))
	}
	named, more := differ, ""
	if len(differ) > 8 {
		named, more = differ[:8], fmt.Sprintf(", and %d more", len(differ)-8)
	}
	return fmt.Sprintf(
		"%d of %d entries it read differ from its newest traced build (by kind: %s): %s%s",
		len(differ),
		len(set.Entries),
		strings.Join(kinds, ", "),
		strings.Join(named, ", "),
		more,
	)
}

// shortValue is what a set records of a value: enough to tell two apart for a person, never the key's input.
func shortValue(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:8])
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }
