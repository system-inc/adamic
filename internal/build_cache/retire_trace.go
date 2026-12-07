package build_cache

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/system-inc/adamic/internal/build_cache/location"
)

// A product test whose traced run is refused is traced once more, and the first run has already recorded, under its
// trace's id, a set for every product it settled and one for the test. Each is valid and the chain of them is acyclic,
// since the run kept a product it built after a read out of the sets it recorded (the window rule), but the second run
// finds those products already built, so the window rule doesn't apply to them, and the first set it records that reads
// one of them closes a ring through the first run's chain: recordUnion refuses it, the product falls back untraced, and
// the tree can't publish (the debug review products of internal/native, Dec 7, #7hmjmvm). No set of the chain can be
// given up alone, since each one is read by the next, and retireRing refuses them as recorded by this tree, but they
// are one run's sets and that run was refused: its sets are the retry's to give up together, before it starts, so it
// builds the products again and records its own.
//
// RetireTraces gives up every set the named traces recorded, or none. It gives up nothing, and the retry goes on as
// before, when a set was recorded since this process began, when a file can't be read, or when a set of another trace
// would lose a value it recorded by it: a product a set outside the traces reads is read by the bytes it recorded
// (readEntry), and retiring the only set that gives them leaves that reader with no way to value, a void on the line
// where it would have been a hit. Which sets another trace's reader still has is read from the sets themselves, the
// product's own directory and the lookup's own refusals (entryFallback), never from a name key, since a reproducible
// product is read by name from every day's traces.
//
// It doesn't cover a refusal whose own trace left no set, nor a ring between two traces that both passed: those keep the
// ring's refusal as it always was.

// RetireVariable names the traces a retry may retire the sets of (RetireRequested): a comma-separated list of trace ids,
// each the base name of a trace directory (readSet.Trace), set by the tree builder on a product test's second run alone.
// Unset or empty, a run retires nothing by trace.
const RetireVariable = "ADAMIC_TRACE_RETIRE"

// RetireRequested is the trace ids RetireVariable names, sorted, each once, and takes the variable out of the
// environment, so the command a traced run starts never sees it, as ADAMIC_TRACE_REPORT is taken out.
func RetireRequested() ([]string, error) {
	value := os.Getenv(RetireVariable)
	if unsetError := os.Unsetenv(RetireVariable); unsetError != nil {
		return nil, fmt.Errorf("%s: %w", RetireVariable, unsetError)
	}
	traces := slices.DeleteFunc(strings.Split(value, ","), func(trace string) bool { return strings.TrimSpace(trace) == "" })
	for index := range traces {
		traces[index] = strings.TrimSpace(traces[index])
	}
	return sortedRetired(traces), nil
}

// A traceReader is one product entry a set of no retired trace holds: the set's owner (a name key), the set's key and
// the entry, which names the product it reads by the value it recorded.
type traceReader struct {
	owner string
	set   readSet
	entry readEntry
}

// RetireTraces gives up every read set the traces recorded, together, and says how many it gave up, or why it gave up
// none: "" with zero when no set carries them. cache is where this process writes, own the trace this process is
// recording under, which is never retired. It holds the cache's graph lock throughout, as recordUnion does when it
// retires, since it writes other products' files.
func RetireTraces(cache string, traces []string, own string) (int, string) {
	traces = slices.DeleteFunc(sortedRetired(traces), func(trace string) bool { return trace == "" })
	if len(traces) == 0 {
		return 0, ""
	}
	if slices.Contains(traces, own) {
		return 0, fmt.Sprintf("trace %s is the one this run is recording", own)
	}
	unlock, lockReadsGraphError := lockReadsGraph(cache)
	if lockReadsGraphError != nil {
		return 0, fmt.Sprintf("the cache's graph lock can't be taken (%v)", lockReadsGraphError)
	}
	defer unlock()
	names, namesError := readsNameKeys(cache)
	if namesError != nil {
		return 0, fmt.Sprintf("the cache's read sets can't be listed (%v)", namesError)
	}
	// mine is every set the traces recorded, by name key, and files the whole file of each name key that holds one: the
	// sets another trace holds beside them are the readers' other ways to value. readers is every product entry of the
	// sets that aren't mine.
	mine := map[string][]readSet{}
	files := map[string]readsFile{}
	var readers []traceReader
	for _, nameKey := range names {
		file, loadReadsError := loadReads(cache, nameKey)
		if loadReadsError != nil {
			return 0, fmt.Sprintf(
				"product %s's read sets can't be read (%v), so what reads the traces' products is unknown",
				nameKey[:min(12, len(nameKey))],
				loadReadsError,
			)
		}
		for _, set := range file.Sets {
			if slices.Contains(traces, set.Trace) {
				mine[nameKey] = append(mine[nameKey], set)
				files[nameKey] = file
				continue
			}
			for _, entry := range set.Entries {
				if entry.Kind == "product" || entry.Kind == productKeyKind {
					readers = append(readers, traceReader{owner: nameKey, set: set, entry: entry})
				}
			}
		}
	}
	if len(mine) == 0 {
		return 0, ""
	}
	count := 0
	for _, nameKey := range slices.Sorted(maps.Keys(mine)) {
		for _, set := range mine[nameKey] {
			recorded, parseError := time.Parse(time.RFC3339, set.Recorded)
			switch {
			case parseError != nil:
				return 0, fmt.Sprintf(
					"product %s's set %s has a recording time %q that doesn't read",
					nameKey[:min(12, len(nameKey))],
					set.Key[:min(12, len(set.Key))],
					set.Recorded,
				)
			case !recorded.Before(processStarted.Truncate(time.Second)):
				return 0, fmt.Sprintf(
					"product %s's set %s was recorded since this process began",
					nameKey[:min(12, len(nameKey))],
					set.Key[:min(12, len(set.Key))],
				)
			}
			count++
		}
	}
	if why := readersKeepTheirValues(cache, traces, mine, files, readers); why != "" {
		return 0, why
	}
	plan := map[string]map[string]readSet{}
	for nameKey, sets := range mine {
		plan[nameKey] = map[string]readSet{}
		for _, set := range sets {
			plan[nameKey][setId(set)] = set
		}
	}
	if retireError := retireSets(
		cache,
		fmt.Sprintf("recorded by trace %s, whose run was refused and is traced again", strings.Join(traces, ", ")),
		plan,
	); retireError != nil {
		return 0, retireError.Error()
	}
	return count, ""
}

// readsNameKeys is every name key with a read set file in any place a lookup reads (location.ReadPlaces), sorted, each
// once. A place that isn't there holds none.
func readsNameKeys(cache string) ([]string, error) {
	var names []string
	for _, place := range location.ReadPlaces(cache) {
		entries, readDirectoryError := os.ReadDir(place)
		if errors.Is(readDirectoryError, fs.ErrNotExist) {
			continue
		}
		if readDirectoryError != nil {
			return nil, readDirectoryError
		}
		for _, entry := range entries {
			if name, isReads := strings.CutSuffix(entry.Name(), ".reads"); isReads && !entry.IsDir() {
				names = append(names, name)
			}
		}
	}
	return sortedRetired(names), nil
}

// readersKeepTheirValues says why retiring mine would take a value from a reader outside the traces, "" when none does.
// A reader's entry (a product read by name key and the value it recorded) loses its value when a set of mine gives it
// today and no other set of that product does: the lookup values the entry through the newest set, or through the one
// that gives the value it recorded (entryProduct), so a value given by mine alone has no way left. A value no set gives
// now isn't lost by this.
func readersKeepTheirValues(
	cache string,
	traces []string,
	mine map[string][]readSet,
	files map[string]readsFile,
	readers []traceReader,
) string {
	known := productMemo{}
	gives := map[string]string{}
	othersOf := map[string][]readSet{}
	for _, reader := range readers {
		held, readsMine := mine[reader.entry.Path]
		if !readsMine {
			continue
		}
		others, counted := othersOf[reader.entry.Path]
		if !counted {
			components := componentsFor(cache, reader.entry.Path, known)
			for _, set := range files[reader.entry.Path].Sets {
				if !slices.Contains(traces, set.Trace) && refusedSet(set, reader.entry.Path, components) == "" {
					others = append(others, set)
				}
			}
			othersOf[reader.entry.Path] = others
		}
		givenByMine, mineError := givesValue(cache, held, reader.entry, gives)
		if mineError != nil {
			return fmt.Sprintf("product %s's set can't be valued (%v)", reader.entry.Path[:min(12, len(reader.entry.Path))], mineError)
		}
		if !givenByMine {
			continue
		}
		givenByOthers, othersError := givesValue(cache, others, reader.entry, gives)
		if othersError != nil {
			return fmt.Sprintf("product %s's set can't be valued (%v)", reader.entry.Path[:min(12, len(reader.entry.Path))], othersError)
		}
		if !givenByOthers {
			return fmt.Sprintf(
				"product %s's set %s reads product %s by a value only the traces' set gives",
				reader.owner[:min(12, len(reader.owner))],
				reader.set.Key[:min(12, len(reader.set.Key))],
				reader.entry.Path[:min(12, len(reader.entry.Path))],
			)
		}
	}
	return ""
}

// givesValue says whether any of sets, sets of the product entry names, has a product in the cache that values as entry
// recorded: its bytes for a product entry, its key for a product key one. A set whose product isn't there gives none.
// gives holds each product's value by kind and key, so a product's bytes are read once.
func givesValue(cache string, sets []readSet, entry readEntry, gives map[string]string) (bool, error) {
	for _, set := range sets {
		held := entry.Kind + "\x00" + set.Key
		value, known := gives[held]
		if !known {
			directory, placed := existingPlace(filepath.Join(cache, set.Key))
			if !placed {
				gives[held] = "\x00"
				continue
			}
			valued, valueError := productEntryValue(entry.Kind, found{key: set.Key, directory: directory})
			if valueError != nil {
				return false, valueError
			}
			value = shortValue(valued)
			gives[held] = value
		}
		if value == entry.Value {
			return true, nil
		}
	}
	return false, nil
}
