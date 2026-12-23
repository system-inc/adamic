package oracle

import (
	"bytes"
	"crypto/sha256"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/internal/leak_check"
	"github.com/system-inc/adamic/go/internal/program_source"
	"github.com/system-inc/adamic/go/tests/oracle/count_products"
)

// updateCounts rewrites the committed per-fixture records with what was measured: go test ./go/tests/oracle -run
// TestCounts -args -update-counts
var updateCounts = flag.Bool(
	"update-counts",
	false,
	"rewrite per-fixture count records with the counts this run measured",
)

// countsDirectory mirrors repository fixture paths, with one committed record per fixture.
const countsDirectory = "testdata/counts"

// Extra counters register source witnesses that need an explicit frontend adapter, each a row of the table.
var additionalFixtureCounts []countCase

// A countCase is one runtime count record: its key, the first column, and prepare, which readies the row: it returns
// what the row runs (the emitted C, and how an input fixture is run), which the row's digest is made of (countDigest),
// and measure, which builds that C counted, runs it and returns the row's counts. A row count_products measures is
// readied for its shard's product as well (countRows).
type countCase struct {
	key     string
	prepare func(*testing.T) (runs string, measure func() string)
}

// countsSampleSeed seeds the fixed tenth of rows every run measures whatever their digests say (countSampled). Changing
// it picks another tenth.
const countsSampleSeed = "counts-sample-v1"

// countSampled is whether the row keyed key is in the fixed sample: the first byte of the sha256 of the seed and the
// key under 26 of 256, the same rows on every run and every machine, about 1 in 10.
func countSampled(key string) bool {
	return cacheKey(countsSampleSeed, key)[:2] < "1a"
}

// countsShared is what every row's digest reads besides the row's own: the harness (count_products.Harness), the
// runtime's sources and the counted build's flags, none of them spelled by the machine.
var countsShared = sync.OnceValues(func() (string, error) {
	runtime, runtimeSourceDigestError := native_runtime.RuntimeSourceDigest()
	if runtimeSourceDigestError != nil {
		return "", runtimeSourceDigestError
	}
	return cacheKey(
		count_products.Harness,
		runtime,
		strings.Join(native_runtime.Flags(native_runtime.Options{Count: true}), " "),
	), nil
})

// countPortable is emitted C as every checkout spells it, for a row's digest: the TypeScript frontend names its source
// file by its absolute path in what a failed non-null assertion says (non_null_boolean.ts:3:17), and a scratch copy's
// path is a temporary directory, so the source file's path becomes <source> and the repository's becomes <repository>.
func countPortable(test *testing.T, source string, absolute string) string {
	test.Helper()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	portable := source
	if absolute != "" {
		portable = strings.ReplaceAll(portable, absolute, "<source>")
	}
	return strings.ReplaceAll(portable, root, "<repository>")
}

// inputTrees are testdata's folders the input fixtures read as they run, which both digests of what they read hold
// (countInputs, inputIdentity): an edit in a folder it leaves out keeps the result and the count of each that reads it.
var inputTrees = []string{"node_fs_directory_inputs", "reading", "reading_bytes", "walking"}

// Every folder of testdata an input fixture names a path of is in inputTrees. Mutant: reading_bytes taken out of
// inputTrees, and read_binary_files.a is named.
func TestTheInputTreesHoldEveryFolderAnInputFixtureReads(test *testing.T) {
	test.Parallel()
	entries, readDirectoryError := os.ReadDir("testdata")
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	for _, fixture := range inputFixtures {
		source, readError := os.ReadFile(filepath.Join(repository, fixture.path))
		if readError != nil {
			test.Fatal(readError)
		}
		for _, entry := range entries {
			names := strings.Contains(string(source), "'"+entry.Name()+"/") ||
				strings.Contains(string(source), "'"+entry.Name()+"'")
			if entry.IsDir() && names && !slices.Contains(inputTrees, entry.Name()) {
				test.Errorf("%s reads testdata/%s, which inputTrees leaves out", fixture.path, entry.Name())
			}
		}
	}
}

// countInputs is the trees an input fixture reads as it runs (inputTrees) as every checkout holds them, for an input
// row's digest: each entry by its path from the repository, what it is (a directory, a file, executable or not, or a
// link and its target) and a file by the sha256 of what it holds. Nothing else of its mode: a checkout's umask spells
// the rest, and git keeps only the executable bit.
var countInputs = sync.OnceValues(func() (string, error) {
	parts := []string{"count-inputs-v1"}
	for _, name := range inputTrees {
		walkError := filepath.WalkDir(filepath.Join(
			repository,
			"go",
			"tests",
			"oracle",
			"testdata",
			name,
		), func(path string, entry os.DirEntry, pathError error) error {
			if pathError != nil {
				return pathError
			}
			relative, relativePathError := filepath.Rel(repository, path)
			if relativePathError != nil {
				return relativePathError
			}
			info, statError := os.Lstat(path)
			if statError != nil {
				return statError
			}
			switch {
			case info.Mode()&os.ModeSymlink != 0:
				target, readLinkError := os.Readlink(path)
				if readLinkError != nil {
					return readLinkError
				}
				parts = append(parts, "link "+filepath.ToSlash(relative)+" "+target)
			case info.IsDir():
				parts = append(parts, "directory "+filepath.ToSlash(relative))
			default:
				contents, readError := os.ReadFile(path)
				if readError != nil {
					return readError
				}
				parts = append(parts, fmt.Sprintf(
					"file %s executable %v %x",
					filepath.ToSlash(relative),
					info.Mode()&0o111 != 0,
					sha256.Sum256(contents),
				))
			}
			return nil
		})
		if walkError != nil {
			return "", walkError
		}
	}
	return cacheKey(parts...), nil
})

// countDigest is the digest of the row keyed key that runs runs, as its last column holds it.
func countDigest(test *testing.T, key string, runs string) string {
	test.Helper()
	shared, countsSharedError := countsShared()
	if countsSharedError != nil {
		test.Fatal(countsSharedError)
	}
	return cacheKey(shared, key, runs)[:16]
}

// countsLine is the line a counted build writes last to stderr (runtime/count.c).
var countsLine = leak_check.CountsLine

// pinnedStack is a command run with an 8 MiB stack, whatever the stack of whoever runs the test: a
// fixture that recurses until the stack runs out is counted at the depth it reached, which moves with
// the stack's size (ulimit -s), and the table has to be the same on every machine. The shell's ulimit
// is POSIX's, on Linux and macOS alike; where the hard limit won't allow 8 MiB, it fails out loud.
func pinnedStack(name string, arguments ...string) (string, []string) {
	return "/bin/sh", append([]string{"-c", `ulimit -s 8192 && exec "$0" "$@"`, name}, arguments...)
}

// uncounted is the fixtures the table leaves out, each for the reason the table's header gives: a
// count that measures something other than counting.
var uncounted = map[string]bool{
	// It lists the shared testdata directory, so its count moves with any entry another run leaves there (#33h46w1).
	"go/tests/oracle/testdata/node_fs_directory_empty_path.a": true,
	"go/tests/oracle/testdata/stack_overflow.a":               true,
	// Its counted build is clang over its very large C, 70.85 s on a 4-CPU share, over a unit's 60 s; the moves tests
	// build it as products and hold it to Node and the leak check.
	moveObjectsPath: true,
}

// counted lowers a fixture and returns what its row runs, the emitted C and how it is run, and measure, which builds
// that C counted, runs it, and returns its row of the table. An input fixture runs as TestInputAgreesWithNode runs it:
// from its own directory, with its arguments, a directory of its own to write in when it writes, and as nobody when the
// test is root. It must finish, as it must there, so its row counts the whole program and not where it stopped.
func counted(
	test *testing.T,
	path string,
	input bool,
	arguments []string,
	unreadable bool,
	writes bool,
) (string, func() string) {
	test.Helper()
	absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	source, emitError := takeEmitted(path)
	if emitError != nil {
		test.Fatal(emitError)
	}
	runs := fmt.Sprintf(
		"input %v arguments %q unreadable %v writes %v\n%s",
		input,
		arguments,
		unreadable,
		writes,
		countPortable(test, source, absolute),
	)
	if input {
		inputs, countInputsError := countInputs()
		if countInputsError != nil {
			test.Fatal(countInputsError)
		}
		runs = "inputs " + inputs + "\n" + runs
	}
	return runs, countedMeasure(test, path, source, input, arguments, unreadable, writes)
}

// countRows are the rows count_products measures, by key, each as its prepare readied it (countedMeasure,
// interfaceCastCounted, and the environment and realpath counters): a shard's product reads a row here once its prepare
// has run (countMeasurements). A row whose prepare readies none is measured here, in its shard's kept product.
var countRows sync.Map

// countedRow is the row count_products measures for source, counted's C of the fixture at path, run as counted runs it.
// An input fixture runs from its own directory in the checkout, so a rows file holds that directory from the
// repository's root, and the digest of the trees it reads (countInputs), which key its shard.
func countedRow(
	test *testing.T,
	path string,
	source string,
	input bool,
	arguments []string,
	unreadable bool,
	writes bool,
) count_products.Row {
	test.Helper()
	if !input {
		return count_products.Row{
			Key:         path,
			C:           source,
			Run:         count_products.Plain,
			ParallelMap: emitsParallelMap(source),
		}
	}
	inputs, countInputsError := countInputs()
	if countInputsError != nil {
		test.Fatal(countInputsError)
	}
	return count_products.Row{
		Key:            path,
		C:              source,
		Run:            count_products.Input,
		Directory:      filepath.ToSlash(filepath.Dir(path)),
		Arguments:      arguments,
		Unreadable:     unreadable,
		Writes:         writes,
		FileSystemFile: strings.HasPrefix(path, "go/tests/oracle/testdata/node_fs_file_"),
		Inputs:         inputs,
		// It must finish, as TestInputAgreesWithNode wants it to on Node.
		Checked: true,
	}
}

// countedMeasure readies counted's row for its shard's product (countRows), and returns measure, which measures it in
// this process (countedRun).
func countedMeasure(
	test *testing.T,
	path string,
	source string,
	input bool,
	arguments []string,
	unreadable bool,
	writes bool,
) func() string {
	test.Helper()
	countRows.Store(path, countedRow(test, path, source, input, arguments, unreadable, writes))
	return func() string { return countedRun(test, path, source, input, arguments, unreadable, writes) }
}

// countedRun measures counted's row in this process as its shard's product does (countMeasuredHere), the row kept in
// the gate cache by everything it runs, but under -update-counts, which measures afresh.
func countedRun(
	test *testing.T,
	path string,
	source string,
	input bool,
	arguments []string,
	unreadable bool,
	writes bool,
) string {
	test.Helper()
	row := countedRow(test, path, source, input, arguments, unreadable, writes)
	if *updateCounts {
		return countMeasuredHere(test, row)
	}
	given := identity(test)
	// "countproducts": what the cache holds is the row's line as count_products.Measure gives it, where it was the
	// run's output, so its keys are apart from those.
	context := cacheKey(
		given.context,
		"countproducts",
		path,
		fmt.Sprint(input, unreadable, writes),
		cacheKey(arguments...),
	)
	if input {
		context = cacheKey(context, inputIdentity(test))
	}
	key := nativeResultKey(source, given.libraries[2], given.nodeVersion, context)
	return cachedResult(test, given.cache, nativeResults, key, func() string { return countMeasuredHere(test, row) })
}

// countMeasuredHere measures row in this test's process, as its shard's product measures it (count_products.Measure):
// with the clang and the counted runtime archive a counted native.Build here would take, the archive from
// runtime_products' supplier (native_runtime.RuntimeLibraryForSource).
func countMeasuredHere(test *testing.T, row count_products.Row) string {
	test.Helper()
	compiler, pathError := toolchain.Path(native_runtime.CompilerName(native_runtime.Options{Count: true}))
	if pathError != nil {
		test.Fatal(pathError)
	}
	library, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource(
		"",
		row.C,
		native_runtime.Options{Count: true},
	)
	if runtimeLibraryForSourceError != nil {
		test.Fatal(runtimeLibraryForSourceError)
	}
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	measured, measureError := count_products.Measure(row, compiler, root, filepath.Dir(library))
	if measureError != nil {
		test.Fatal(measureError)
	}
	return measured
}

// countCases is every committed runtime count key, in its existing shard order: the lowered fixtures, the input
// fixtures, the node:fs file fixtures, the interface casts, then each extra counter, as registered.
func countCases() []countCase {
	return slices.Concat(countedCases(), interfaceCastCountCases(), additionalFixtureCounts)
}

// countedCases are the cases whose key is the path of the program counted emits for them, nearly every case there is,
// so a shard can have its own emitted ahead by their keys (countMeasurements).
func countedCases() []countCase {
	var cases []countCase
	for _, fixture := range fixtures {
		if fixture.lowers && !uncounted[fixture.path] && !refusedAdamicNonNullFixture(fixture.path) {
			cases = append(cases, countCase{fixture.path, func(test *testing.T) (string, func() string) {
				return counted(test, fixture.path, false, nil, false, false)
			}})
		}
	}
	for _, fixture := range inputFixtures {
		if uncounted[fixture.path] {
			continue
		}
		cases = append(cases, countCase{fixture.path, func(test *testing.T) (string, func() string) {
			return counted(test, fixture.path, true, fixture.arguments, fixture.unreadable, fixture.writes)
		}})
	}
	for _, fixture := range fileSystemFileFixtures {
		path := "go/tests/oracle/testdata/node_fs_file_" + fixture + ".a"
		cases = append(cases, countCase{
			path,
			func(test *testing.T) (string, func() string) { return counted(test, path, true, nil, false, false) },
		})
	}
	return cases
}

// countKeys is every row's key, the key TestCountsAreRecorded's family (families_test.go) owns it by.
func countKeys() []string {
	cases := countCases()
	keys := make([]string, len(cases))
	for index, each := range cases {
		keys[index] = each.key
	}
	return keys
}

// recordedCounts reads independent committed values, never the measurements compared with them.
var recordedCounts = sync.OnceValues(func() (map[string]string, error) {
	return readCountRows(countsDirectory, "runtime", countKeys())
})

// measuredCounts is the rows this run measured under -update-counts, for TestMain to write to their individual files.
var measuredCounts sync.Map

// measuredPredicateCounts holds each predicate fixture measured under -update-counts.
var measuredPredicateCounts sync.Map

// countProductShards is how many products hold the rows' measurements, each the rows familyShard gives it: a runner
// fetches each one, so not one per row, and a change rebuilds only the shards whose rows' digests it moved.
const countProductShards = 16

// countMeasurements is shard's rows, each measured from exactly what it runs, by key. A runner reads them and never
// builds them; TestProduct_CountMeasurements builds them ahead. Each row's prepare lowers it here, as it did; the rows
// it readies for count_products (countRows) are written as a rows file (countRowsFile) and measured by count_products'
// product, keyed by that file and its own code and never by this package's (#a4frknq). The programs are emitted
// beside each other first (emitAhead), since a shard is keyed by their C even when its product is there: one after
// another, the 16 shards took 62 of the 72 seconds this package takes to find every product there (#09jw91a). Every
// one is done before a product is asked for, so none reads inside a lean build's window. A row that readies none is
// measured here, in the shard's kept product, keyed as every row once was (countKeptMeasurements): today the program
// region rows, built with a program region's archives and held to a balanced count, their parse rows' C a product of
// its own, and the function and merged-field ruling rows, whose C is lowered from a copy in a test's temporary
// directory by its path there (rulingProgramAt), so a rows file holding it would be other bytes on every run.
func countMeasurements(test *testing.T, shard int) map[string]string {
	test.Helper()
	var ahead []string
	for _, each := range countedCases() {
		if countInShard(each.key, shard) {
			ahead = append(ahead, each.key)
		}
	}
	emitAhead(ahead)
	var rows []count_products.Row
	var kept []keptCount
	for _, each := range countCases() {
		if !countInShard(each.key, shard) {
			continue
		}
		runs, measure := each.prepare(test)
		if row, readied := countRows.Load(each.key); readied {
			readiedRow, isRow := row.(count_products.Row)
			if !isRow {
				test.Fatalf("countRows holds %T for %s, not a count_products row", row, each.key)
			}
			rows = append(rows, readiedRow)
		} else {
			kept = append(kept, keptCount{each.key, runs, measure})
		}
	}
	measured := map[string]string{}
	if len(rows) > 0 {
		root, absolutePathError := filepath.Abs(repository)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		encoded, sets, rowsError := count_products.Rows(rows, root)
		if rowsError != nil {
			test.Fatal(rowsError)
		}
		file := countRowsFile(test, shard, encoded)
		archives := make([]string, len(sets))
		read := []build_cache.Inputs{countRowsInputs(shard, encoded)}
		for index, set := range sets {
			archives[index] = countArchive(test, set)
			read = append(read, linkedArchive(test, native_runtime.Options{Count: true}, set))
		}
		maps.Copy(measured, countMeasurementsIn(test, count_products.Product(test, file, root, archives, read...)))
	}
	if len(kept) > 0 {
		maps.Copy(measured, countKeptMeasurements(test, shard, kept))
	}
	return measured
}

// countInShard is whether the row keyed key is one of shard's, the one place a row's shard is chosen: every key is in
// exactly one of countProductShards (TestACountRowsChangeMovesExactlyItsShard).
func countInShard(key string, shard int) bool {
	return familyShard(key, countProductShards) == shard
}

// Changing one row's C moves exactly one shard's rows file, the one countInShard puts it in, and no other: so a
// compiler change that moves one row's C rebuilds one shard, and a shard's rows are its own (Correctness, condition 2
// on #a4frknq). The rows are stand-ins, one per key the table holds, selected into their shards as countMeasurements
// selects them. Mutant: countInShard taking every row into every shard, and all 16 shards' files move.
func TestACountRowsChangeMovesExactlyItsShard(test *testing.T) {
	test.Parallel()
	keys := countKeys()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	files := func(changed string) [countProductShards][]byte {
		test.Helper()
		var encoded [countProductShards][]byte
		for shard := range countProductShards {
			var rows []count_products.Row
			for _, key := range keys {
				if !countInShard(key, shard) {
					continue
				}
				code := "int main(void) { return 0; } /* " + key + " */\n"
				if key == changed {
					code += "/* one byte more */\n"
				}
				rows = append(rows, count_products.Row{Key: key, C: code, Run: count_products.Plain})
			}
			if len(rows) == 0 {
				continue
			}
			file, _, rowsError := count_products.Rows(rows, root)
			if rowsError != nil {
				test.Fatal(rowsError)
			}
			encoded[shard] = file
		}
		return encoded
	}
	before := files("")
	changed := keys[len(keys)/2]
	after := files(changed)
	var moved []int
	for shard := range countProductShards {
		if !bytes.Equal(before[shard], after[shard]) {
			moved = append(moved, shard)
		}
	}
	if want := familyShard(changed, countProductShards); !slices.Equal(moved, []int{want}) {
		test.Errorf("changing %s's C moved shards %v, want exactly its own, %d", changed, moved, want)
	}
	for _, key := range keys {
		in := 0
		for shard := range countProductShards {
			if countInShard(key, shard) {
				in++
			}
		}
		if in != 1 {
			test.Errorf("%s is in %d shards, want exactly one", key, in)
		}
	}
}

// countRowsFile is shard's rows file, encoded, as a product of its own, which count_products' product reads by its
// bytes: a file a test wrote outside every product is a read of temp its window didn't make (agreement_products' C,
// #egjbcre). It's keyed by the bytes it holds, so building it only writes them.
func countRowsFile(test *testing.T, shard int, encoded []byte) string {
	test.Helper()
	directory := build_cache.Product(test, countRowsInputs(shard, encoded), func(directory string) error {
		return os.WriteFile(filepath.Join(directory, "rows.json"), encoded, 0o644)
	})
	return filepath.Join(directory, "rows.json")
}

// countRowsInputs key shard's rows file by the bytes it holds.
func countRowsInputs(shard int, encoded []byte) build_cache.Inputs {
	return build_cache.Inputs{
		Name: "count-measurement rows",
		Flags: []string{
			fmt.Sprintf("shard %d of %d", shard, countProductShards),
			fmt.Sprintf("rows %x", sha256.Sum256(encoded)),
		},
	}
}

// countArchive is the directory of the counted runtime archive a program turning on the features of set links, the one
// a counted native.Build of it here would link, from runtime_products' supplier
// (native_runtime.RuntimeLibraryForSource).
func countArchive(test *testing.T, set []string) string {
	test.Helper()
	var source strings.Builder
	for _, feature := range set {
		fmt.Fprintf(&source, "#define %s 1\n", feature)
	}
	library, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource(
		"",
		source.String(),
		native_runtime.Options{Count: true},
	)
	if runtimeLibraryForSourceError != nil {
		test.Fatal(runtimeLibraryForSourceError)
	}
	return filepath.Dir(library)
}

// A keptCount is a row its shard measures here, in its kept product (countKeptMeasurements): its key, what it runs, and
// its measure, as its prepare readied them.
type keptCount struct {
	key     string
	runs    string
	measure func() string
}

// countKeptMeasurements is the rows kept, of shard's, measured here, each by its own measure, in a product keyed as
// count-measurements was: by each row's key and digest (countDigest), and the clang that builds it by its report. A
// traced build's read set holds only what its build reads, and the C is emitted before it, so the digest carries what
// the row runs into the key.
func countKeptMeasurements(test *testing.T, shard int, kept []keptCount) map[string]string {
	test.Helper()
	compiler, pathError := toolchain.Path("clang")
	if pathError != nil {
		test.Fatal(pathError)
	}
	// The files are what a row is measured with beside the C its digest holds: the code that builds, runs and reads
	// each kind of kept row, and the pin and the manifest that say which TypeScript files the parse rows parse.
	inputs := build_cache.Inputs{
		Name: "count-measurements kept",
		Files: []string{
			"adamic/language/source.json",
			"go/compiler",
			"go/internal",
			"go/tests/oracle/counts_test.go",
			"go/tests/oracle/function_rulings_main_test.go",
			"go/tests/oracle/oracle_test.go",
			"go/tests/oracle/program_region_counts_test.go",
			"go/tests/oracle/program_region_parse_counts_test.go",
			"go/tests/oracle/program_region_parse_test.go",
			"go/tests/oracle/program_region_products_test.go",
			"go/tests/oracle/program_region_source_test.go",
			"go/tests/oracle/testdata/program_region/parse_manifest.json",
		},
		Flags:     []string{fmt.Sprintf("shard %d of %d", shard, countProductShards)},
		Toolchain: []string{build_cache.CompilerReport(compiler)},
	}
	for _, each := range kept {
		inputs.Flags = append(inputs.Flags, each.key+" "+countDigest(test, each.key, each.runs))
	}
	inputs = holding(test, inputs, countKeptReads(test, kept)...)
	return countMeasurementsIn(test, build_cache.Product(test, inputs, func(directory string) error {
		var rows strings.Builder
		for _, each := range kept {
			fmt.Fprintf(&rows, "%s\t%s\n", each.key, each.measure())
		}
		return os.WriteFile(filepath.Join(directory, "rows.tsv"), []byte(rows.String()), 0o644)
	}))
}

// countKeptReads are the products the measures of kept read: the counted archive of each set of features the C a row
// runs turns on, a program region's and the ordinary one, and for a parse row the binary it runs and the corpus that
// binary parses.
func countKeptReads(test *testing.T, kept []keptCount) []build_cache.Inputs {
	test.Helper()
	var read []build_cache.Inputs
	seen := map[string]bool{}
	for _, each := range kept {
		features := native_runtime.Features(each.runs)
		if set := strings.Join(features, " "); !seen[set] {
			seen[set] = true
			for _, region := range []bool{false, true} {
				read = append(
					read,
					linkedArchive(test, native_runtime.Options{ProgramRegion: region, Count: true}, features),
				)
			}
		}
		for _, enabled := range []bool{false, true} {
			if each.key != "Program region: "+programParseCountRelative(enabled) {
				continue
			}
			binary, inputsError := programParseBuildInputs(
				repositoryRoot(test),
				enabled,
				false,
				linkedArchive(test, native_runtime.Options{ProgramRegion: enabled, Count: true}, features),
			)
			if inputsError != nil {
				test.Fatal(inputsError)
			}
			read = append(read, binary, program_source.Inputs(test, repository))
		}
	}
	return read
}

// countMeasurementsIn is the rows a product's rows.tsv holds, by key: a line each, its key, a tab and its row.
func countMeasurementsIn(test *testing.T, directory string) map[string]string {
	test.Helper()
	contents, readError := os.ReadFile(filepath.Join(directory, "rows.tsv"))
	if readError != nil {
		test.Fatal(readError)
	}
	measured := map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(string(contents), "\n"), "\n") {
		if key, row, found := strings.Cut(line, "\t"); found {
			measured[key] = row
		}
	}
	return measured
}

// countShardMeasurements is each shard's measurements, read once in a process by the first row that needs them.
var countShardMeasurements [countProductShards]struct {
	once     sync.Once
	measured map[string]string
}

// countMeasured is the row keyed key as its shard's product measured it, or "" when the product couldn't be had (the
// test that first asked for it says why).
func countMeasured(test *testing.T, key string) string {
	test.Helper()
	return countShard(test, familyShard(key, countProductShards))[key]
}

// countShard is shard's measurements, had once in a process by whichever test asks first: its product test or one of
// its rows. Keying a product lowers every row the shard holds, so a run that read a shard in its product test and
// again in its first row lowered each row twice (+9% on the oracle unit, Golem, #frgdx02).
func countShard(test *testing.T, index int) map[string]string {
	test.Helper()
	shard := &countShardMeasurements[index]
	shard.once.Do(func() { shard.measured = countMeasurements(test, index) })
	return shard.measured
}

// countMeasurementProducts builds shard's product ahead, in the tree build, and in a run finds it for the shard's rows.
//
// Its tests are sequential, never test.Parallel(): each settles its shard's count_products product, a lean build keyed
// by its own window, and go runs no parallel top-level test's body until every sequential one has finished, so no other
// test reads inside the window to put its reads in a shard's key (go/compiler/lower's files, as it lowers, among them).
// No oracle test leaves a goroutine reading past its end either, a watcher or a server: every one a test starts is done
// before it returns (moves_test.go's two emitters, each received; output_test.go's prompt reader, received;
// cache_test.go's workers, waited for). Inside its window a shard's rows run four at a time, every one finished before
// its build returns (count_products.BuildCountMeasurements). Keying a shard still lowers each of its rows first, so a
// run of them all lowers one shard at a time.
func countMeasurementProducts(test *testing.T, shard int) {
	test.Helper()
	if os.Getenv("ADAMIC_STAGE3_FIXTURE") != "" {
		test.Skip("go/tests/typescript/fixtures' oracle hook counts nothing")
	}
	if countShard(test, shard) == nil {
		test.Fatalf("count-measurements shard %d couldn't be had: the test that first asked for it says why", shard)
	}
}

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements00(test *testing.T) { countMeasurementProducts(test, 0) }

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements01(test *testing.T) { countMeasurementProducts(test, 1) }

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements02(test *testing.T) { countMeasurementProducts(test, 2) }

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements03(test *testing.T) { countMeasurementProducts(test, 3) }

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements04(test *testing.T) { countMeasurementProducts(test, 4) }

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements05(test *testing.T) { countMeasurementProducts(test, 5) }

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements06(test *testing.T) { countMeasurementProducts(test, 6) }

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements07(test *testing.T) { countMeasurementProducts(test, 7) }

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements08(test *testing.T) { countMeasurementProducts(test, 8) }

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements09(test *testing.T) { countMeasurementProducts(test, 9) }

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements10(test *testing.T) { countMeasurementProducts(test, 10) }

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements11(test *testing.T) { countMeasurementProducts(test, 11) }

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements12(test *testing.T) { countMeasurementProducts(test, 12) }

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements13(test *testing.T) { countMeasurementProducts(test, 13) }

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements14(test *testing.T) { countMeasurementProducts(test, 14) }

// Not parallel: its shard's lean window keys every read the process makes while it's open (countMeasurementProducts).
func TestProduct_CountMeasurements15(test *testing.T) { countMeasurementProducts(test, 15) }

// A shard's rows file is the same bytes however many times its rows are readied, and in whatever order: one row of each
// way count_products runs one, readied twice in opposite orders, encodes to one file, so a shard's key moves only with
// what its rows run. The checked predicate and statements_small TypeScript rows are lowered from a fresh copy in a
// temporary directory each time they're readied, under a logical name, so a C that named its copy's directory would
// encode apart. Mutants: count_products.Rows writing rows in the order it's handed them, or ranging over a map of them,
// rather than sorted by key; checkedPredicateCounted lowering the copy under its own path rather than its logical name,
// so its C names its temporary directory.
func TestACountRowsFileIsTheSameBytesTwice(test *testing.T) {
	test.Parallel()
	// A plain row, input rows with arguments that aren't valid UTF-8 and with a directory to write in, a node:fs file
	// fixture, an environment row and a realpath row, and a checked predicate row and a statements_small TypeScript
	// row, whose C is lowered from a copy in a test's temporary directory under its logical name, so each is readied
	// from another copy each time.
	keys := []string{
		"dedication/dedication.a",
		"go/tests/oracle/testdata/arguments.a",
		"go/tests/oracle/testdata/walk.a",
		"go/tests/oracle/testdata/node_fs_file_close.a",
		"go/tests/oracle/testdata/process_env/reads.a",
		"go/tests/oracle/testdata/host_realpath/paths.a",
		"go/compiler/lower/testdata/predicates_checked/true.a (.ts checked mode)",
		"go/tests/oracle/testdata/statements_small_typescript/nonnull.a",
	}
	cases := map[string]countCase{}
	for _, each := range countCases() {
		cases[each.key] = each
	}
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	readied := func(order []string) []byte {
		test.Helper()
		var rows []count_products.Row
		for _, key := range order {
			each, found := cases[key]
			if !found {
				test.Fatalf("%s is no count row", key)
			}
			each.prepare(test)
			row, held := countRows.Load(key)
			if !held {
				test.Fatalf("%s readied no count_products row", key)
			}
			readiedRow, isRow := row.(count_products.Row)
			if !isRow {
				test.Fatalf("countRows holds %T for %s, not a count_products row", row, key)
			}
			rows = append(rows, readiedRow)
		}
		encoded, _, rowsError := count_products.Rows(rows, root)
		if rowsError != nil {
			test.Fatal(rowsError)
		}
		return encoded
	}
	reversed := slices.Clone(keys)
	slices.Reverse(reversed)
	first, second := readied(keys), readied(reversed)
	if !bytes.Equal(first, second) {
		at := 0
		for at < min(len(first), len(second)) && first[at] == second[at] {
			at++
		}
		test.Errorf(
			"one shard's rows, readied twice, encoded to %d and %d bytes, apart from byte %d",
			len(first),
			len(second),
			at,
		)
	}
}

// TestCountsAreRecorded is a family (families_test.go): TestCountsAreRecorded_000 and on each hold the rows their
// shard owns to their committed files, so a change fails until that fixture's record is updated. A row's
// counts come from its measurement product (countMeasured), which the tree build measured from exactly what the row
// runs now; a sampled row (countSampled) and the planted row are measured here as well. Under -update-counts they
// measure every row, and TestMain writes each measured record.
func runCountsShard(test *testing.T, shard int) {
	test.Helper()
	planted, probing := familyProbe("TestCountsAreRecorded")
	cases := countCases()
	keys := countKeys()
	indices := familyCases(test, "TestCountsAreRecorded", shard, keys)
	if !*updateCounts {
		countShardsAhead(test, shard, keys, indices)
	}
	for _, index := range indices {
		each := cases[index]
		test.Run(each.key, func(test *testing.T) {
			test.Parallel()
			if *updateCounts {
				_, measure := each.prepare(test)
				measuredCounts.Store(each.key, measure())
				return
			}
			recorded, recordedCountsError := recordedCounts()
			if recordedCountsError != nil {
				test.Fatalf("%v: record the counts with -update-counts", recordedCountsError)
			}
			want := recorded[each.key]
			if probing && each.key == planted {
				// TestFamiliesCatchAPlantedCase's mutant: the row as recorded, one allocation more.
				if fields := strings.Split(want, " | "); len(fields) == 7 {
					allocations, allocationsError := strconv.Atoi(fields[1])
					if allocationsError != nil {
						test.Fatalf("%s's recorded allocations: %v", each.key, allocationsError)
					}
					fields[1] = strconv.Itoa(allocations + 1)
					want = strings.Join(fields, " | ")
				}
			}
			measured := countMeasured(test, each.key)
			if !probing {
				regenerateCountRecord(test, "runtime", each.key, measured)
			}
			if measured == "" {
				test.Fatalf(
					"%s holds no measurement of %s",
					fmt.Sprintf("count-measurements shard %d", familyShard(each.key, countProductShards)),
					each.key,
				)
			}
			if measured != want {
				test.Errorf(
					"the counts changed and %s wasn't updated with them (go test ./go/tests/oracle -run TestCountsAreRecorded -count=1 -args -update-counts):\nrecorded: %s\nmeasured: %s",
					countFile("runtime", each.key),
					want,
					measured,
				)
			}
			if countSampled(each.key) || probing && each.key == planted {
				_, measure := each.prepare(test)
				if row := measure(); row != want {
					test.Errorf(
						"the counts changed and %s wasn't updated with them (go test ./go/tests/oracle -run TestCountsAreRecorded -count=1 -args -update-counts):\nrecorded: %s\nmeasured here: %s",
						countFile("runtime", each.key),
						want,
						row,
					)
				}
			}
		})
	}
}

// countShardsAhead has, before a shard's rows start, the measurements of every product shard they read, starting from
// the one its own number names and going round. The first to ask keys a product shard by lowering every row it holds,
// one after another, and a row that asked first held one of the package's parallel slots while the rows behind it held
// the rest, waiting: oracle#1/11, which holds all 32 shards and none of the product tests, keyed its 16 products almost
// one at a time on one core, 73 s on Golem where its tests' own work is a fraction (#s1g24yh). Asked here, by the
// shards' own tests, eight shards key eight products at once, and a row finds its measurement had.
func countShardsAhead(test *testing.T, shard int, keys []string, indices []int) {
	test.Helper()
	read := map[int]bool{}
	for _, index := range indices {
		read[familyShard(keys[index], countProductShards)] = true
	}
	for offset := range countProductShards {
		if product := (shard + offset) % countProductShards; read[product] {
			countShard(test, product)
		}
	}
}

// The predicate records retain their own schema and independent measurements.
func TestCountsAreRecordedTable(test *testing.T) {
	test.Parallel()
	if *updateCounts {
		for key, row := range predicateCountsTable(test) {
			measuredPredicateCounts.Store(key, row)
		}
		return
	}
	keys, predicateCountKeysError := predicateCountKeys()
	if predicateCountKeysError != nil {
		test.Fatal(predicateCountKeysError)
	}
	if _, readCountRowsError := readCountRows(countsDirectory, "predicates", keys); readCountRowsError != nil {
		test.Fatal(readCountRowsError)
	}
}

// writeCounts preserves unmeasured records and writes measured rows through the portable writer.
// A selector naming no runtime measurement still fails rather than silently doing nothing.
func writeCounts() error {
	rows := map[string]string{}
	measured := 0
	for _, key := range countKeys() {
		if row, ok := measuredCounts.Load(key); ok {
			measuredRow, isText := row.(string)
			if !isText {
				return fmt.Errorf("measuredCounts holds %T for %s, not a row's text", row, key)
			}
			rows[key] = measuredRow
			measured++
		} else {
			row, readCountRowError := readCountRow(countsDirectory, "runtime", key)
			if readCountRowError != nil {
				return readCountRowError
			}
			rows[key] = row
		}
	}
	if measured == 0 {
		return fmt.Errorf(
			"-update-counts measured no runtime record: select the shards with -run TestCountsAreRecorded, unanchored",
		)
	}
	keys, predicateCountKeysError := predicateCountKeys()
	if predicateCountKeysError != nil {
		return predicateCountKeysError
	}
	predicates := map[string]string{}
	for _, key := range keys {
		if row, ok := measuredPredicateCounts.Load(key); ok {
			measuredRow, isText := row.(string)
			if !isText {
				return fmt.Errorf("measuredPredicateCounts holds %T for %s, not a row's text", row, key)
			}
			predicates[key] = measuredRow
		} else {
			row, readCountRowError := readCountRow(countsDirectory, "predicates", key)
			if readCountRowError != nil {
				return readCountRowError
			}
			predicates[key] = row
		}
	}
	return writeCountFiles(countsDirectory, rows, predicates)
}
