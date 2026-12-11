package build_cache

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache/location"
)

// A product test whose traced run is refused is traced once more, and the first run has already recorded, under its
// trace's id, a set for every product it settled and one for the test. Each is valid and the chain of them is acyclic,
// since the run kept a product it built after a read out of the sets it recorded (the window rule), but the second run
// finds those products already built, so the window rule doesn't apply to them, and the first set it records that reads
// one of them closes a ring through the first run's chain: recordUnion refuses it, the product falls back untraced, and
// the tree can't publish (the debug review products of go/compiler/native, Dec 7, #7hmjmvm). No set of the chain can be
// given up alone, since each one is read by the next, and retireRing refuses them as recorded by this tree, but they
// are one run's sets and that run was refused: its sets are the retry's to give up together, before it starts, so it
// builds the products again and records its own.
//
// RetireTraces gives up every set the named traces recorded, or none. It gives up nothing, and the retry goes on as
// before, when a set was recorded since this process began, when a file can't be read, when a write fails (the files it
// wrote are put back), or when a reader of another trace would lose a value it recorded by: a product a set outside the
// traces reads is read by the bytes it recorded (readEntry), and retiring the only set that gives them leaves that
// reader with no way to value, a void on the line where it would have been a hit. Whether a reader keeps its value is
// the lookup's own answer (entryProduct), asked before and again with the traces' sets hidden (hiddenTraces), so it
// counts a stand-in only when the lookup would use it: a set that evaluates on this tree, whose product is where its
// evaluated key puts it, within the pass's fallback bound. A name key says none of that, since a reproducible product
// is read by name from every day's traces.
//
// Known misses, each a lost hit and never a wrong key: a reader another process records between the guard's answer and
// the write (`recordReads` takes the product's file lock and not the graph lock, which every product lookup can reach),
// a sibling product test's reader in its own output directory, which the guard can't see until that test copies in (the
// retry builds again the products it uses and records sets giving the same bytes, so only a product it doesn't use is
// left without one), and a file another process writes between the snapshot a failed write puts back from and that put
// back.
//
// It doesn't cover a refusal whose own trace left no set, nor a ring between two traces that both passed: those keep
// the ring's refusal as it always was.

// RetireVariable names the traces a retry may retire the sets of (RetireRequested): a comma-separated list of trace
// ids, each the base name of a trace directory (readSet.Trace), set by the tree builder on a product test's second run
// alone. Unset or empty, a run retires nothing by trace.
const RetireVariable = "ADAMIC_TRACE_RETIRE"

// retireTracePattern is a trace id's shape: the base name of a trace directory, a UTC time and a unique number
// (cmd/traced).
var retireTracePattern = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-[0-9]+$`)

// RetireRequested is the trace ids RetireVariable names, sorted, each once, and takes the variable out of the
// environment, so the command a traced run starts never sees it, as ADAMIC_TRACE_REPORT is taken out. An id that isn't
// a trace directory's base name refuses the whole variable: no id is returned and the error names it, so a malformed
// list retires nothing.
func RetireRequested() ([]string, error) {
	value := os.Getenv(RetireVariable)
	if unsetError := os.Unsetenv(RetireVariable); unsetError != nil {
		return nil, fmt.Errorf("%s: %w", RetireVariable, unsetError)
	}
	var traces []string
	for _, trace := range strings.Split(value, ",") {
		trace = strings.TrimSpace(trace)
		switch {
		case trace == "":
		case !retireTracePattern.MatchString(trace):
			return nil, fmt.Errorf("%s names %q, which is no trace id", RetireVariable, trace)
		default:
			traces = append(traces, trace)
		}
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
	sortedTraces := slices.DeleteFunc(sortedRetired(traces), func(trace string) bool { return trace == "" })
	if len(sortedTraces) == 0 {
		return 0, ""
	}
	if slices.Contains(sortedTraces, own) {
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
	// mine is every set the traces recorded, by name key. readers is every product entry of the sets that aren't mine.
	mine := map[string][]readSet{}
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
			if slices.Contains(sortedTraces, set.Trace) {
				mine[nameKey] = append(mine[nameKey], set)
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
	if why := readersKeepTheirValues(cache, sortedTraces, mine, readers); why != "" {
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
		fmt.Sprintf(
			"recorded by trace %s, whose run was refused and is traced again",
			strings.Join(sortedTraces, ", "),
		),
		plan,
		sortedTraces,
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
// A reader's entry (a product read by name key and the value it recorded) is asked of the lookup itself (entryProduct),
// in a pass of its own: once as the cache stands, and again with the traces' sets hidden (hiddenTraces), so the answer
// is the one the retire would leave, the lookup's refusals, evaluation and fallback bound included. An entry the lookup
// values as recorded today and no longer values then is lost by this retire; one it doesn't value today isn't.
func readersKeepTheirValues(cache string, traces []string, mine map[string][]readSet, readers []traceReader) string {
	root, rootError := repositoryRoot()
	if rootError != nil {
		return fmt.Sprintf("the tree's root can't be found (%v), so what the readers value can't be asked", rootError)
	}
	// A reader is asked once for each of its entries, in a pass of its own: the pass a lookup of that set would make,
	// with its own fallback bound (fallbackBound), so what an earlier reader spent never decides a later one's answer.
	type question struct {
		reader traceReader
		held   string
	}
	var asked []question
	seen := map[string]bool{}
	for _, reader := range readers {
		if _, readsMine := mine[reader.entry.Path]; !readsMine {
			continue
		}
		held := strings.Join(
			[]string{reader.owner, reader.set.Key, reader.entry.Kind, reader.entry.Path, reader.entry.Value},
			"\x00",
		)
		if !seen[held] {
			seen[held] = true
			asked = append(asked, question{reader: reader, held: held})
		}
	}
	// ask is whether the lookup values each question's entry as it recorded, every reader set in a fresh pass.
	ask := func() map[string]bool {
		passes := map[string]productMemo{}
		answers := map[string]bool{}
		for _, one := range asked {
			pass := strings.Join([]string{one.reader.owner, one.reader.set.Key}, "\x00")
			if _, held := passes[pass]; !held {
				passes[pass] = productMemo{freshLookups: &productLookup{done: true}}
			}
			answers[one.held] = entryValued(root, cache, one.reader.entry, passes[pass])
		}
		return answers
	}
	valued := ask()
	tracesToHide := traces
	hiddenTraces.Store(&tracesToHide)
	defer hiddenTraces.Store(nil)
	after := ask()
	for _, one := range asked {
		if valued[one.held] && !after[one.held] {
			return fmt.Sprintf(
				"product %s's set %s reads product %s by a value only the traces' sets give the lookup",
				one.reader.owner[:min(12, len(one.reader.owner))],
				one.reader.set.Key[:min(12, len(one.reader.set.Key))],
				one.reader.entry.Path[:min(12, len(one.reader.entry.Path))],
			)
		}
	}
	return ""
}

// entryValued says whether the lookup values entry as it recorded: the product its name key finds (entryProduct) gives
// the value entry holds. A lookup that fails, or finds no product, values nothing.
func entryValued(root, cache string, entry readEntry, known productMemo) bool {
	product, entryProductError := entryProduct(root, cache, entry, 0, known)
	if entryProductError != nil || product.key == "" {
		return false
	}
	value, valueError := productEntryValue(entry.Kind, product)
	return valueError == nil && shortValue(value) == entry.Value
}
