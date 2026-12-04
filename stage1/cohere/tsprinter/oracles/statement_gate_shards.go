package oracles

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/buildcache"
	"github.com/system-inc/adamic/internal/childguard"
	"github.com/system-inc/adamic/internal/toolchain"
)

// The partition as every statement test of one process shares it. Each shard's
// protocol and specifications are held as bytes: the files statementShards wrote
// belong to the test that built the partition and are removed when that test ends.
type StatementGateShards struct {
	Cases, Want, Specs    string
	Shards                []statementShard
	texts, specifications [][]byte
	builder               string
}

// One shard's protocol and specifications, written where its own test reads them.
func (gate *StatementGateShards) Shard(test *testing.T, number int) statementShard {
	test.Helper()
	directory := test.TempDir()
	shard := gate.Shards[number]
	shard.Text = filepath.Join(directory, fmt.Sprintf("statement-shard-%03d.txt", number))
	shard.Specs = filepath.Join(directory, fmt.Sprintf("statement-shard-%03d.json", number))
	if writeError := os.WriteFile(shard.Text, gate.texts[number], 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if writeError := os.WriteFile(shard.Specs, gate.specifications[number], 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return shard
}

var StatementCaseContexts sync.Map

var statementGateShardsShared struct {
	once   sync.Once
	shards *StatementGateShards
}

// The first statement test in a process partitions the corpus through
// statementShards, with every whole-corpus check it makes: each pinned upstream
// record present, every stable key unique and the union exact. The partition is
// a pure function of the corpus product, so later tests in the process read it
// rather than repeat it: each shard and each of the 32 library oracle products
// re-partitioned all 58,497 cases and rewrote all 16 shard files, 1.0 to 1.9 s
// apiece. TestStatementsAgainstGoAndPrettierUnion still builds and checks its own.
func StatementGateShardsOnce(test *testing.T) *StatementGateShards {
	test.Helper()
	// printerCorpusFiles skips without a TypeScript source. Skip here, before the
	// once, so every test skips alike rather than failing on the builder's skip.
	if os.Getenv("ADAMIC_TYPESCRIPT_SOURCE") == "" {
		printerCorpusFiles(test)
	}
	shared := &statementGateShardsShared
	shared.once.Do(func() {
		cases, want, specs := StatementCorpus(test)
		gate := &StatementGateShards{Cases: cases, Want: want, Specs: specs, builder: test.Name()}
		for _, shard := range StatementShards(test, cases, want, specs) {
			text, readError := os.ReadFile(shard.Text)
			if readError != nil {
				test.Fatal(readError)
			}
			specifications, readError := os.ReadFile(shard.Specs)
			if readError != nil {
				test.Fatal(readError)
			}
			gate.Shards = append(
				gate.Shards,
				statementShard{Indices: shard.Indices, Labels: shard.Labels, Want: shard.Want},
			)
			gate.texts, gate.specifications = append(gate.texts, text), append(gate.specifications, specifications)
		}
		shared.shards = gate
	})
	if shared.shards == nil {
		test.Fatal("statement shard preparation failed")
	}
	if shared.shards.builder != test.Name() {
		test.Logf("union: checked once in this process by %s", shared.shards.builder)
	}
	return shared.shards
}

var statementLibraryHashShared struct {
	once sync.Once
	hash string
}

// Every npm library oracle keys by the bytes of the ADAMIC_TS_PRETTIER install,
// which each shard and each library oracle product hashed whole again.
func StatementLibraryHashOnce(test *testing.T) string {
	test.Helper()
	shared := &statementLibraryHashShared
	shared.once.Do(func() { shared.hash = StatementDirectoryHash(test, os.Getenv("ADAMIC_TS_PRETTIER")) })
	if shared.hash == "" {
		test.Fatal("npm Prettier hash failed")
	}
	return shared.hash
}

func statementProduct(test *testing.T, inputs buildcache.Inputs, build func(dir string) error) string {
	test.Helper()
	return oracleProduct(test, inputs, func(dir string) error {
		start, cpu := time.Now(), StatementCpu()
		if buildError := build(dir); buildError != nil {
			return buildError
		}
		test.Logf("build %s: %.3fs, %.3f CPU s", inputs.Name, time.Since(start).Seconds(), StatementCpu()-cpu)
		return nil
	})
}

func StatementBytesHash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func statementFileHash(test *testing.T, path string) string {
	test.Helper()
	data, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	return StatementBytesHash(data)
}

// External npm inputs cannot appear in repository-relative Inputs.Files.
// WalkDir visits names lexically; hash every name and byte, refusing symlinks.
func StatementDirectoryHash(test *testing.T, directory string) string {
	test.Helper()
	hash := sha256.New()
	walkError := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("oracle input symlink: %s", path)
		}
		if entry.IsDir() {
			return nil
		}
		name, relativePathError := filepath.Rel(directory, path)
		if relativePathError != nil {
			return relativePathError
		}
		data, readError := os.ReadFile(path)
		if readError != nil {
			return readError
		}
		fmt.Fprintf(hash, "%d:%s:%d:", len(name), name, len(data))
		hash.Write(data)
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

// Linux accounting includes all reaped descendants (oracle, Node and clang).
func StatementCpu() float64 {
	var self syscall.Rusage
	var children syscall.Rusage
	if getrusageError := syscall.Getrusage(syscall.RUSAGE_SELF, &self); getrusageError != nil {
		// Invariant: getrusage fails only for an unknown who or an unwritable buffer, and both are fixed here.
		panic(getrusageError)
	}
	if getrusageError := syscall.Getrusage(syscall.RUSAGE_CHILDREN, &children); getrusageError != nil {
		// Invariant: getrusage fails only for an unknown who or an unwritable buffer, and both are fixed here.
		panic(getrusageError)
	}
	return float64(self.Utime.Sec+self.Stime.Sec+children.Utime.Sec+children.Stime.Sec) +
		float64(self.Utime.Usec+self.Stime.Usec+children.Utime.Usec+children.Stime.Usec)/1e6
}

// Indices, rather than labels (which repeat in synthetic cases), are the case IDs.
type statementShard struct {
	Indices           []int
	Labels            []string
	Text, Specs, Want string
}

// Keys use a file's relative path, node mode and ordinal within that file/mode.
// Repository growth cannot change another file's assignment. Generated cases
// use their generator file and mode, with an ordinal local to that mode. A label
// names its file under root or upstream, or as the stored product does (#tqrqx60),
// repo/ or typescript/ and the path inside it, and both spellings key alike.
func StatementCaseKeys(items []PrinterCase, root, upstream string) ([]string, error) {
	keys := make([]string, len(items))
	counts := map[string]int{}
	for index, item := range items {
		base := "stage1/cohere/tsprinter/testdata/statements_side_test.go:" + item.Label
		end := strings.LastIndex(item.Label, ":")
		if end >= 0 {
			start := strings.LastIndex(item.Label[:end], ":")
			if start < 0 {
				return nil, fmt.Errorf("invalid statement label %q", item.Label)
			}
			path, absolutePathError := filepath.Abs(
				outputLabel(item.Label[:start], readingLabelRoots(root, upstream), false),
			)
			if absolutePathError != nil {
				return nil, absolutePathError
			}
			relative, relativePathError := filepath.Rel(root, path)
			if relativePathError != nil {
				return nil, relativePathError
			}
			if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				relative, relativePathError = filepath.Rel(upstream, path)
				if relativePathError != nil {
					return nil, relativePathError
				}
				if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
					return nil, fmt.Errorf("statement outside corpus roots: %s", path)
				}
				relative = "typescript@050880ce59e30b356b686bd3144efe24f875ebc8/" + filepath.ToSlash(relative)
			}
			base = filepath.ToSlash(relative) + ":" + item.Label[end+1:]
		}
		keys[index] = fmt.Sprintf("%s:%d", base, counts[base])
		counts[base]++
	}
	return keys, nil
}

const StatementsAgainstGoAndPrettierShards = 16

func StatementPartition(keys []string) ([][]int, error) {
	shards := make([][]int, StatementsAgainstGoAndPrettierShards)
	seen := map[string]bool{}
	for id, key := range keys {
		if seen[key] {
			return nil, fmt.Errorf("repeated stable case key %q", key)
		}
		seen[key] = true
		digest := sha256.Sum256([]byte(key))
		var value uint64
		for _, character := range digest[:8] {
			value = value<<8 | uint64(character)
		}
		number := int(value % uint64(StatementsAgainstGoAndPrettierShards))
		shards[number] = append(shards[number], id)
	}
	if statementUnionError := StatementUnion(len(keys), shards); statementUnionError != nil {
		return nil, statementUnionError
	}
	return shards, nil
}

func StatementUnion(count int, shards [][]int) error {
	if len(shards) != StatementsAgainstGoAndPrettierShards {
		return fmt.Errorf("enumerated %d shards, want %d", len(shards), StatementsAgainstGoAndPrettierShards)
	}
	seen := make([]bool, count)
	total := 0
	for number, ids := range shards {
		if len(ids) == 0 {
			return fmt.Errorf("shard-%03d is empty", number)
		}
		for _, id := range ids {
			if id < 0 || id >= count {
				return fmt.Errorf("shard-%03d: extra case ID %d", number, id)
			}
			if seen[id] {
				return fmt.Errorf("shard-%03d: repeated case ID %d", number, id)
			}
			seen[id] = true
			total++
		}
	}
	for id, found := range seen {
		if !found {
			return fmt.Errorf("missing case ID %d", id)
		}
	}
	if total != count {
		return fmt.Errorf("union count %d, want %d", total, count)
	}
	return nil
}

func StatementShards(test *testing.T, cases, want, specs string) []statementShard {
	test.Helper()
	text, readError := os.ReadFile(cases)
	if readError != nil {
		test.Fatal(readError)
	}
	data, readError := os.ReadFile(specs)
	if readError != nil {
		test.Fatal(readError)
	}
	var items []PrinterCase
	if decodeError := json.Unmarshal(data, &items); decodeError != nil {
		test.Fatal(decodeError)
	}
	rows := strings.Split(strings.TrimSuffix(string(text), "\n"), "\n")
	answers := strings.Split(strings.TrimSuffix(want, "\n"), "\n")
	if len(rows) != len(items) || len(answers) != len(items) {
		test.Fatalf("enumeration: %d inputs, %d specifications, %d answers", len(rows), len(items), len(answers))
	}
	// The shared comparator's full-corpus upstream-presence check belongs here;
	// each leaf then checks the exact pinned outcomes for its own cases.
	for _, record := range UpstreamOutcomes(test) {
		if record.Family != "statements" {
			continue
		}
		found := false
		for _, item := range items {
			if strings.HasSuffix(item.Label, record.Label) && item.Source == record.Source {
				if item.Want != record.Go {
					test.Fatalf("%s: recorded Go outcome changed", record.Label)
				}
				found = true
				break
			}
		}
		if !found {
			test.Fatalf("recorded upstream case absent: %s", record.Label)
		}
	}
	root, absolutePathError := filepath.Abs(Repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	upstream, absolutePathError := filepath.Abs(os.Getenv("ADAMIC_TYPESCRIPT_SOURCE"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	keys, statementCaseKeysError := StatementCaseKeys(items, root, upstream)
	if statementCaseKeysError != nil {
		test.Fatal(statementCaseKeysError)
	}
	partition, statementPartitionError := StatementPartition(keys)
	if statementPartitionError != nil {
		test.Fatal(statementPartitionError)
	}
	dir := test.TempDir()
	result := make([]statementShard, len(partition))
	projected := make([][]int, len(partition))
	for number, ids := range partition {
		shard := statementShard{
			Indices: ids,
			Text:    filepath.Join(dir, fmt.Sprintf("statement-shard-%03d.txt", number)),
			Specs:   filepath.Join(dir, fmt.Sprintf("statement-shard-%03d.json", number)),
		}
		var input strings.Builder
		var expected strings.Builder
		subset := make([]PrinterCase, 0, len(ids))
		for _, id := range ids {
			input.WriteString(rows[id] + "\n")
			expected.WriteString(answers[id] + "\n")
			subset = append(subset, items[id])
			shard.Labels = append(shard.Labels, fmt.Sprintf("case %d %s", id, items[id].Label))
			projected[number] = append(projected[number], id)
		}
		shard.Want = expected.String()
		encoded, encodeError := json.Marshal(subset)
		if encodeError != nil {
			test.Fatal(encodeError)
		}
		if writeError := os.WriteFile(shard.Text, []byte(input.String()), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		if writeError := os.WriteFile(shard.Specs, encoded, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		result[number] = shard
	}
	if statementUnionError := StatementUnion(len(items), projected); statementUnionError != nil {
		test.Fatal(statementUnionError)
	}
	return result
}

// statementContext is a case command's context: the shard's deadline, or a context the test cancels at its end. Setup
// has no clock of its own; cancellation still kills the child's whole process group (childguard).
func statementContext(test *testing.T) context.Context {
	test.Helper()
	if value, ok := StatementCaseContexts.Load(test); ok {
		caseContext, isContext := value.(context.Context)
		if !isContext {
			test.Fatalf("StatementCaseContexts holds a %T for %s, not a context", value, test.Name())
		}
		return caseContext
	}
	cancelContext, cancel := context.WithCancel(context.Background())
	test.Cleanup(cancel)
	return cancelContext
}

// StatementExecute runs name with this process's environment and environment added, in its own process group under
// the case's context, and returns what it printed and how it exited. A child that never started fails the test; one
// that ran and failed is a result. Output is read through childguard.Capture, to its end with no timer deciding when:
// exec's copying under a five-second WaitDelay reported exec.ErrWaitDelay whenever the reads hadn't reached EOF five
// seconds after the child exited, and that error came with a ProcessState, so it passed here as exit 0 with the output
// cut where the reads were closed (#n3gk22h's shape). Only an exit error is a result now, told by its ProcessState: an
// error beside a clean exit is never the child's (Capture's reads ended by the context, or the context's own), and an
// exit error is the one error that comes with a failed exit. Reading it there, not with errors.As, keeps os/exec out of
// this package, which the gate's compiler dependency census would read as a launcher. The run had no stall guard to
// lose (Unbounded), and the case's context and the unit's own ceiling bound it.
func StatementExecute(test *testing.T, environment []string, name string, arguments ...string) Run {
	test.Helper()
	caseContext := statementContext(test)
	command := toolchain.CommandContextIn(caseContext, "", name, arguments...)
	command.Env = append(os.Environ(), environment...)
	stdout, stderr, captureError := childguard.Capture(caseContext, command)
	if captureError != nil && (command.ProcessState == nil || command.ProcessState.Success()) {
		test.Fatalf("running %s: %v", name, captureError)
	}
	return Run{Stdout: stdout, Stderr: stderr, ExitCode: command.ProcessState.ExitCode()}
}

func statementCorpusBuild(test *testing.T) (string, string, string) {
	test.Helper()
	directory := test.TempDir()
	root, absolutePathError := filepath.Abs(Repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	files := printerCorpusFiles(test)
	// This count is fixed by the upstream commit, never by the live case total.
	upstream, absolutePathError := filepath.Abs(os.Getenv("ADAMIC_TYPESCRIPT_SOURCE"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	upstreamFiles, repositoryFiles := 0, 0
	for _, file := range files {
		path, absolutePathError := filepath.Abs(file)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		relative, relativePathError := filepath.Rel(upstream, path)
		if relativePathError != nil {
			test.Fatal(relativePathError)
		}
		if relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			upstreamFiles++
		} else {
			repositoryFiles++
		}
	}
	if upstreamFiles != 77 {
		test.Fatalf("TypeScript 050880ce src/compiler: %d .ts files, want pinned 77", upstreamFiles)
	}
	if repositoryFiles == 0 {
		test.Fatal("repository statement corpus is empty")
	}
	oracleDirectory := PrinterGateGoOracle(test)
	flags := []string{"Go oracle sha256=" + statementFileHash(test, oracleDirectory+"/oracle"), "width=80"}
	// An input under ADAMIC_TYPESCRIPT_SOURCE is named by the tree it is in, not where this machine keeps it
	// (#t37sw0f).
	for _, file := range files {
		path, absolutePathError := filepath.Abs(file)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		flags = append(
			flags,
			"input="+tsPrinterOutputLabel(path, root, upstream, true)+" sha256="+statementFileHash(test, file),
		)
	}
	product := statementProduct(test, buildcache.Inputs{
		Name: "tsprinter-statements-oracle-output-v1",
		Files: []string{
			"stage1/cohere/tsprinter/oracles/oracles.go",
			"stage1/cohere/tsprinter/oracles/expression_gate_units.go",
			"stage1/cohere/tsprinter/oracles/statement_gate_shards.go",
		},
		Flags: flags, Toolchain: []string{runtime.Version(), runtime.GOOS, runtime.GOARCH},
	}, func(dir string) error {
		// Requests are scratch inputs. Publish only the oracle's four output files.
		request, encodeError := json.Marshal(map[string]any{"Files": files, "Directory": dir})
		if encodeError != nil {
			return encodeError
		}
		if writeError := os.WriteFile(directory+"/request.json", request, 0o644); writeError != nil {
			return writeError
		}
		caseContext := statementContext(test)
		command := toolchain.CommandContextIn(
			caseContext,
			"",
			oracleDirectory+"/oracle",
			"-test.v",
			"-test.count=1",
			"-test.run=^TestAdamicStatementCorpus$",
			"-test.timeout=0",
		)
		command.Dir = root + "/cohere"
		command.Env = append(os.Environ(), "ADAMIC_TS_STATEMENT_REQUEST="+directory+"/request.json")
		// Read through childguard.Capture for StatementExecute's reason, stdout then stderr: a five-second WaitDelay
		// could fail a corpus run that had finished. The stall guard it loses watched a run that prints its one `RUN`
		// line and then nothing until its summary, so it was never progress; the product unit's ceiling bounds it.
		stdout, stderr, captureError := childguard.Capture(caseContext, command)
		output := append(stdout, stderr...)
		if captureError != nil {
			return fmt.Errorf("Go statement corpus: %w\n%s", captureError, output)
		}
		test.Log(string(output))
		// The oracle labels each case by its file's path here; the product names it repo/ or typescript/ and the path
		// inside, as the expression outputs do, so a runner reading Workshop's product keys the same cases (#tqrqx60).
		return TsPrinterRewriteMetadata(dir, root, upstream, true)
	})
	directory = product
	if keep := os.Getenv("ADAMIC_TS_STATEMENT_KEEP"); keep != "" {
		if createDirectoryError := os.MkdirAll(keep, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		for _, name := range []string{"cases.txt", "answers.txt", "cases.json", "coverage.json"} {
			data, readError := os.ReadFile(directory + "/" + name)
			if readError != nil {
				test.Fatal(readError)
			}
			if writeError := os.WriteFile(keep+"/"+name, data, 0o644); writeError != nil {
				test.Fatal(writeError)
			}
		}
	}
	answers, readError := os.ReadFile(directory + "/answers.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	PlanCorpus(test, directory+"/cases.txt")
	return directory + "/cases.txt", string(answers), directory + "/cases.json"
}

func StatementLibraryOracle(
	test *testing.T,
	number, side int,
	shard statementShard,
	libraryHash, library string,
) string {
	test.Helper()
	return PrinterGateOnce(test, fmt.Sprintf("statement-library-%d-%d", number, side), func() string {
		return libraryOracle(test, "statements", number, side, shard.Specs, libraryHash, library, statementShards)
	})
}

// libraryOracle is family's case shard number's npm (side 0) or embedded (side 1) Prettier answers: node running the
// library's script over the shard's cases. The cases name their files by absolute path, hashed out of Key's reach, so
// the hash reads them as the tree spells them; the npm library is keyed by its bytes (npm bytes sha256), the embedded
// one by Files, neither by where it is, and NODE_PATH is a location (#t37sw0f). The test binary isn't an input: the
// oracle is node running the script over the cases, and hashing the binary keyed a product apart between Workshop's go
// test and a runner's prebuilt binary of the same package (landable-10, key check).
//
// It's a LeanProductOf build (#zb9268t, Node's and Tests' rulings), keyed by its own window, so what its test read
// before it never keys it: two cold builds of one commit keyed these shards apart through what their processes had read
// first. libraryOracleBuild is handed the script, the library and the shard's cases, which it reads from the shards
// product (shards, a product of its own), never from a file this test wrote, which the window could only key by where
// it sits. A process that may not build an oracle finds it (oracleFound) and never builds it.
func libraryOracle(
	test *testing.T,
	family string,
	number, side int,
	specs, libraryHash, library string,
	shards func(*testing.T) string,
) string {
	test.Helper()
	name, script, files, oracleFlags := "npm", "testdata/expressions.mjs", []string{
		"stage1/cohere/tsprinter/testdata/expressions.mjs",
		"stage1/cohere/tsprinter/testdata/tsc-upstream-differences.json",
		"stage1/cohere/tsprinter/testdata/prettier-differences.json",
	}, []string{"npm bytes sha256=" + libraryHash}
	libraryDirectory := library
	if side == 1 {
		name, script = "embedded", "testdata/embedded.mjs"
		bundles, absolutePathError := filepath.Abs(filepath.Join(Repository, "cohere/internal/format/prettier/bundles"))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		libraryDirectory = bundles
		files = []string{
			"stage1/cohere/tsprinter/testdata/embedded.mjs",
			"stage1/cohere/tsprinter/testdata/tsc-upstream-differences.json",
			"cohere/internal/format/prettier/bundles",
		}
		oracleFlags = nil
	}
	scriptPath, absolutePathError := filepath.Abs(script)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	root, absolutePathError := filepath.Abs(Repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	upstream, absolutePathError := filepath.Abs(os.Getenv("ADAMIC_TYPESCRIPT_SOURCE"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	data, readError := os.ReadFile(specs)
	if readError != nil {
		test.Fatal(readError)
	}
	cases := StatementBytesHash(
		[]byte(strings.ReplaceAll(strings.ReplaceAll(string(data), upstream+"/", "typescript/"), root+"/", "repo/")),
	)
	inputs := oracleInputs(buildcache.Inputs{
		Name:  fmt.Sprintf("tsprinter-%s-%s-oracle-shard-%03d-v1", family, name, number),
		Files: files,
		Flags: append(
			oracleFlags,
			"cases sha256="+cases,
			"library="+name,
			"script="+scriptPath,
			"width=80",
			"NODE_OPTIONS="+os.Getenv("NODE_OPTIONS"),
		),
		Toolchain: []string{runtime.GOOS, runtime.GOARCH, buildcache.Tool("node", "--version")},
	})
	if directory, found, oracleFoundError := oracleFound(
		inputs,
		oracleProducer,
		buildcache.Tracing(),
	); oracleFoundError != nil {
		test.Fatal(oracleFoundError)
	} else if found {
		return directory
	}
	// The shard's cases as the shards product holds them, the same bytes this process partitioned, or the key's cases
	// sha256 would name cases the build never read.
	held := filepath.Join(shards(test), fmt.Sprintf("shard-%03d.json", number))
	data, readError = os.ReadFile(held)
	if readError != nil {
		test.Fatal(readError)
	}
	if got := StatementBytesHash(data); got != cases {
		test.Fatalf(
			"%s shard %03d: the shards product holds cases sha256 %s, and this process partitioned %s",
			family,
			number,
			got,
			cases,
		)
	}
	start, cpu := time.Now(), StatementCpu()
	directory := buildcache.LeanProductOf(
		test,
		buildcache.Handed{Inputs: inputs, Paths: []string{scriptPath, libraryDirectory, held}},
		libraryOracleBuild,
	)
	test.Logf("%s: %.3fs, %.3f CPU s", inputs.Name, time.Since(start).Seconds(), StatementCpu()-cpu)
	return directory
}

// libraryOracleBuild runs node over what it's handed, the script, the library and the shard's cases, and keeps the
// answers it prints. It's a top-level function of what it's handed alone (buildcache.LeanProductOf): no test, no
// package state (TestALibraryOraclesBuildReadsNoStateButItsInitializers). node runs in its own process group, read
// through childguard.Capture for StatementExecute's reason: under a five-second WaitDelay an exec.ErrWaitDelay passed
// the exit check as code 0, and the product stored the answers cut where the reads were closed. Capture kills the group
// once node exits, so nothing node left behind can hold a read open; the product unit's ceiling bounds the run.
func libraryOracleBuild(handed buildcache.Handed, directory string) error {
	backgroundContext := context.Background()
	command := toolchain.CommandContextIn(backgroundContext, "", "node", handed.Paths...)
	command.Env = os.Environ()
	// As in StatementExecute, an error beside a clean exit is never node's answer.
	stdout, stderr, captureError := childguard.Capture(backgroundContext, command)
	if captureError != nil && (command.ProcessState == nil || command.ProcessState.Success()) {
		return fmt.Errorf("running node: %w", captureError)
	}
	if code := command.ProcessState.ExitCode(); code != 0 || len(stderr) != 0 {
		return fmt.Errorf("%s exit %d: %s", handed.Inputs.Name, code, stderr)
	}
	return os.WriteFile(filepath.Join(directory, "answers.txt"), stdout, 0o644)
}

// canonicalRoot and canonicalSource stand for the checkout and the TypeScript source in a shards build: a corpus
// product's labels are already repo/ and typescript/ (TsPrinterRewriteMetadata), and a case's stable key is its path
// inside either, the same whatever they're spelled as.
const canonicalRoot, canonicalSource = "/repo", "/typescript"

// statementShards is the statement shards product, once per process: shard-NNN.json for each of the
// StatementsAgainstGoAndPrettierShards shards, the cases StatementShards gives it, built from the statement corpus
// product.
func statementShards(test *testing.T) string {
	test.Helper()
	return PrinterGateOnce(test, "statement-shards", func() string {
		corpus := filepath.Dir(StatementGateShardsOnce(test).Cases)
		return buildcache.LeanProductOf(test, buildcache.Handed{
			Inputs: shardsInputs("statements", StatementsAgainstGoAndPrettierShards),
			Paths:  []string{corpus},
		}, statementShardsBuild)
	})
}

// expressionShards is the expression shards product, once per process: shard-NNN.json for each case unit, the cases
// ExpressionUnits gives it, built from the expression corpus product.
func expressionShards(test *testing.T) string {
	test.Helper()
	return PrinterGateOnce(test, "expression-shards", func() string {
		corpus := ExpressionGateUnitsOnce(test).corpus
		return buildcache.LeanProductOf(test, buildcache.Handed{
			Inputs: shardsInputs("expressions", ExpressionsAgainstGoAndPrettierShards-1),
			Paths:  []string{corpus},
		}, expressionShardsBuild)
	})
}

// shardsInputs key a family's shards product: the corpus product it's handed keys it through its window, and the code
// that partitions it through the recipe.
func shardsInputs(family string, count int) buildcache.Inputs {
	return oracleInputs(buildcache.Inputs{
		Name: "tsprinter-" + family + "-shards-v1",
		Files: []string{
			"stage1/cohere/tsprinter/oracles/oracles.go",
			"stage1/cohere/tsprinter/oracles/expression_gate_units.go",
			"stage1/cohere/tsprinter/oracles/statement_gate_shards.go",
		},
		Flags:     []string{fmt.Sprintf("shards=%d", count)},
		Toolchain: []string{runtime.GOOS, runtime.GOARCH},
	})
}

// statementShardsBuild partitions the statement corpus product it's handed as StatementShards does, each shard's cases
// as StatementShards writes them.
func statementShardsBuild(handed buildcache.Handed, directory string) error {
	cases, corpusCasesError := corpusCases(handed.Paths[0])
	if corpusCasesError != nil {
		return corpusCasesError
	}
	keys, statementCaseKeysError := StatementCaseKeys(cases, canonicalRoot, canonicalSource)
	if statementCaseKeysError != nil {
		return statementCaseKeysError
	}
	partition, statementPartitionError := StatementPartition(keys)
	if statementPartitionError != nil {
		return statementPartitionError
	}
	return writeShards(directory, cases, partition)
}

// expressionShardsBuild partitions the expression corpus product it's handed as ExpressionUnits does.
func expressionShardsBuild(handed buildcache.Handed, directory string) error {
	cases, corpusCasesError := corpusCases(handed.Paths[0])
	if corpusCasesError != nil {
		return corpusCasesError
	}
	keys, statementCaseKeysError := StatementCaseKeys(cases, canonicalRoot, canonicalSource)
	if statementCaseKeysError != nil {
		return statementCaseKeysError
	}
	partition, expressionPartitionError := expressionPartition(
		expressionCaseKeys(keys),
		ExpressionsAgainstGoAndPrettierShards-1,
	)
	if expressionPartitionError != nil {
		return expressionPartitionError
	}
	return writeShards(directory, cases, partition)
}

// corpusCases are a corpus product's cases.
func corpusCases(corpus string) ([]PrinterCase, error) {
	data, readError := os.ReadFile(filepath.Join(corpus, "cases.json"))
	if readError != nil {
		return nil, readError
	}
	var cases []PrinterCase
	return cases, json.Unmarshal(data, &cases)
}

// writeShards writes each shard of partition's cases to shard-NNN.json, encoded as the partitioning tests encode them.
func writeShards(directory string, cases []PrinterCase, partition [][]int) error {
	for number, indices := range partition {
		subset := make([]PrinterCase, 0, len(indices))
		for _, index := range indices {
			subset = append(subset, cases[index])
		}
		encoded, encodeError := json.Marshal(subset)
		if encodeError != nil {
			return encodeError
		}
		if writeError := os.WriteFile(
			filepath.Join(directory, fmt.Sprintf("shard-%03d.json", number)),
			encoded,
			0o644,
		); writeError != nil {
			return writeError
		}
	}
	return nil
}

func StatementCorpus(test *testing.T) (string, string, string) {
	test.Helper()
	directory := PrinterGateOnce(
		test,
		"statement-corpus",
		func() string { cases, _, _ := statementCorpusBuild(test); return filepath.Dir(cases) },
	)
	answers, readError := os.ReadFile(directory + "/answers.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	return directory + "/cases.txt", string(answers), directory + "/cases.json"
}
