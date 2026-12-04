package css

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/stage1/cohere/css/oracles"
)

// Each declaration and leaf calls the same recipe through a process-local Once.
// Cached source trees live with their product, never in a declaring test's TempDir.
type cssExecutable struct{ binary, javascript, source string }

var cssExecutableOnce [5]sync.Once
var cssExecutables [5]cssExecutable

// variant -1 is the regular sanitized printer; 0..2 are its mutants;
// variant 3 is the unsanitized printer used by macOS's leaks tool.
func cssPrinterProduct(test *testing.T, variant int) cssExecutable {
	test.Helper()
	index := variant + 1
	cssExecutableOnce[index].Do(func() {
		sanitize := variant != 3
		inputs := build_cache.Inputs{
			Name: "css-printer-executable-" + strconv.Itoa(variant),
			Files: []string{
				"stage1/cohere/css",
				"stage1/cohere/selector",
				"stage1/cohere/values",
				"stage1/cohere/media_query",
				"stage1/cohere/css_strings",
				"stage1/cohere/css_numbers",
				"internal",
				"bridge/typescript_go",
				"cohere/policy",
				"cohere/internal",
				"cohere/rule_runner",
				"cohere/go.mod",
				"cohere/go.sum",
				"cohere/libraries/typescript_go/tsc",
				"cohere/libraries/typescript_shim",
				"go.mod",
				"go.work",
			},
			Flags: append(
				native_runtime.Flags(native_runtime.Options{Sanitize: sanitize}),
				"variant="+strconv.Itoa(variant),
				"ADAMIC_NATIVE_SPLIT="+os.Getenv("ADAMIC_NATIVE_SPLIT"),
			),
			Toolchain: []string{runtime.Version(), build_cache.CompilerReport("clang"), runtime.GOOS, runtime.GOARCH},
		}
		directory := build_cache.Product(test, inputs, func(dir string) error {
			var mutation *mutant
			if variant >= 0 && variant < len(printerMutants) {
				mutation = &printerMutants[variant]
			}
			original := portDirectory(test, mutation)
			if moveTreeError := moveTree(filepath.Dir(original), filepath.Join(dir, "sources")); moveTreeError != nil {
				return moveTreeError
			}
			source := filepath.Join(dir, "sources/css/print_main.ts")
			checked, loadError := load.Load([]string{source})
			if loadError != nil {
				return loadError
			}
			program, lowerError := lower.Lower(test.Context(), checked)
			if lowerError != nil {
				return lowerError
			}
			code := native.C(program)
			if writeError := os.WriteFile(filepath.Join(dir, "main.c"), []byte(code), 0o644); writeError != nil {
				return writeError
			}
			if writeError := os.WriteFile(
				filepath.Join(dir, "main.mjs"),
				[]byte(javascript.JavaScript(program)),
				0o644,
			); writeError != nil {
				return writeError
			}
			return native.Build(code, filepath.Join(dir, "native"), native_runtime.Options{Sanitize: sanitize})
		})
		cssExecutables[index] = cssExecutable{
			filepath.Join(directory, "native"),
			filepath.Join(directory, "main.mjs"),
			filepath.Join(directory, "sources/css/print_main.ts"),
		}
	})
	if cssExecutables[index].binary == "" {
		test.Fatalf(
			"css printer product %d unavailable: its build failed earlier in this process (see that test's log)",
			variant,
		)
	}
	return cssExecutables[index]
}

// cssOracleRequest is what a Go oracle reads from ADAMIC_PORT_REQUEST: the cases it answers and where it writes the
// answers, with the port's corpus enumeration reading Repository, Roots and Fixtures and the printer reading Mode.
type cssOracleRequest struct {
	Answers    string
	Cases      string
	Fixtures   string   `json:",omitempty"`
	Mode       string   `json:",omitempty"`
	Repository string   `json:",omitempty"`
	Roots      []string `json:",omitempty"`
}

func cssOracleRun(caller *testing.T, binary, test string, request cssOracleRequest) {
	caller.Helper()
	data, encodeError := json.Marshal(request)
	if encodeError != nil {
		caller.Fatal(encodeError)
	}
	path := filepath.Join(caller.TempDir(), "request.json")
	if writeError := os.WriteFile(path, data, 0o644); writeError != nil {
		caller.Fatal(writeError)
	}
	command := bounded(caller, binary, "-test.run=^"+test+"$", "-test.timeout=0", "-test.v")
	repo, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		caller.Fatal(absolutePathError)
	}
	command.Dir = filepath.Join(repo, "cohere", "internal", "format", "css")
	if test == "TestAdamicPortCases" {
		command.Dir = filepath.Join(command.Dir, "postcss")
	}
	command.Env = append(os.Environ(), "ADAMIC_PORT_REQUEST="+path)
	output, combinedOutputError := child_guard.CombinedOutput(
		command,
		child_guard.Options{Stall: oracles.ChildStallLimit},
	)
	if combinedOutputError != nil {
		caller.Fatalf("oracle: %v %s", combinedOutputError, output)
	}
	caller.Logf("%s", output)
}

func cssPrinterCases(test *testing.T, oracle string) string {
	test.Helper()
	directory := test.TempDir()
	cases := filepath.Join(directory, "cases.txt")
	answers := filepath.Join(directory, "answers.txt")
	repo, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	cssOracleRun(test, oracle, "TestAdamicPortCases", cssOracleRequest{
		Cases:      cases,
		Answers:    answers,
		Repository: repo,
		Roots:      oracles.CorpusRoots(),
		Fixtures:   os.Getenv("ADAMIC_CSS_FIXTURES"),
	})
	return cases
}

func cssPrinterAnswers(test *testing.T, oracle, cases, mode string) string {
	test.Helper()
	answers := filepath.Join(test.TempDir(), "answers.txt")
	cssOracleRun(
		test,
		oracle,
		"TestAdamicPrinterCases",
		cssOracleRequest{Cases: cases, Answers: answers, Mode: mode},
	)
	data, readError := os.ReadFile(answers)
	if readError != nil {
		test.Fatal(readError)
	}
	return string(data)
}

type cssCase struct {
	id   int
	line string
}

// Ownership depends only on the case bytes, not corpus order or other cases.
func cssPrinterOwner(line string, count int) int {
	sum := sha256.Sum256([]byte(line))
	return int(binary.LittleEndian.Uint64(sum[:8]) % uint64(count))
}

func cssPartition(lines []string, count int) [][]cssCase {
	shards := make([][]cssCase, count)
	for id, line := range lines {
		owner := cssPrinterOwner(line, count)
		shards[owner] = append(shards[owner], cssCase{id, line})
	}
	return shards
}

func cssUnion(lines []string, shards [][]cssCase, count int) error {
	if len(shards) != count {
		return fmt.Errorf("enumerated %d shards, want %d", len(shards), count)
	}
	seen := make([]bool, len(lines))
	total := 0
	for _, shard := range shards {
		for _, cssCase := range shard {
			if cssCase.id < 0 || cssCase.id >= len(lines) || seen[cssCase.id] {
				return fmt.Errorf("missing or repeated case id %d", cssCase.id)
			}
			if cssCase.line != lines[cssCase.id] {
				return fmt.Errorf("case id %d differs from unsplit enumeration", cssCase.id)
			}
			seen[cssCase.id] = true
			total++
		}
	}
	if total != len(lines) {
		return fmt.Errorf("union has %d cases, want %d", total, len(lines))
	}
	for id, found := range seen {
		if !found {
			return fmt.Errorf("missing case id %d", id)
		}
	}
	return nil
}

func cssShardFile(test *testing.T, cases []cssCase) string {
	test.Helper()
	var builder strings.Builder
	for _, cssCase := range cases {
		builder.WriteString(cssCase.line)
		builder.WriteByte('\n')
	}
	path := filepath.Join(test.TempDir(), "cases.txt")
	if writeError := os.WriteFile(path, []byte(builder.String()), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return path
}

func cssAgreement(result run, expected string) error {
	if result.exitCode != 0 || len(result.stderr) != 0 {
		return fmt.Errorf("exit %d stderr %s", result.exitCode, result.stderr)
	}
	if difference := firstDifference(string(result.stdout), expected); difference != "" {
		return fmt.Errorf("%s", difference)
	}
	return nil
}

type cssModeShard struct {
	mode   string
	mutant int
	cases  []cssCase
}

// cssModePlan is the printer's shards: first the unmutated printer, each mode by cssPrinterPartitions content-hash
// partitions, then each mutant in each mode over exactly its witnesses, witnesses[mutant][mode] (cssPrinterWitnesses).
// A case's id names its check group ((mutant+1)*2 + mode) times the corpus size plus its line, so no two shards share
// an id.
func cssModePlan(lines []string, witnesses [][][]int) []cssModeShard {
	plan := cssPrinterUnmutatedPlan(lines)
	for variant := range witnesses {
		for modeIndex := range cssPrinterModes {
			plan = append(plan, cssPrinterMutantShard(lines, variant, modeIndex, witnesses[variant][modeIndex]))
		}
	}
	return plan
}

// cssPrinterUnmutatedPlan is the plan's first 128 shards, which read no witnesses.
func cssPrinterUnmutatedPlan(lines []string) []cssModeShard {
	var plan []cssModeShard
	for modeIndex, mode := range cssPrinterModes {
		for _, part := range cssPartition(lines, cssPrinterPartitions) {
			unit := cssModeShard{mode: mode, mutant: -1}
			for _, entry := range part {
				unit.cases = append(unit.cases, cssCase{modeIndex*len(lines) + entry.id, entry.line})
			}
			plan = append(plan, unit)
		}
	}
	return plan
}

// cssPrinterWitnessesRun is how many of a mutant's witnesses its shard runs. The witnesses gather the corpus's big
// stylesheets, where a mutant differs: run over all of them the six shards' own work came to about 137 s a run on the
// Mac, one shard 43 s, where 64 apiece keeps each near a second. The product still holds and checks every witness
// (Loom's ruling B on #tpjban7).
const cssPrinterWitnessesRun = 64

// cssPrinterChosenWitnesses is the rule that picks them: the smallest witnesses by bytes, ties by case id, never by
// hand, back in corpus order. Ids outside the corpus are left for cssModeUnion to refuse.
func cssPrinterChosenWitnesses(lines []string, ids []int) []int {
	var chosen []int
	for _, id := range ids {
		if id >= 0 && id < len(lines) {
			chosen = append(chosen, id)
		}
	}
	slices.SortFunc(
		chosen,
		func(left, right int) int {
			return cmp.Or(cmp.Compare(len(lines[left]), len(lines[right])), cmp.Compare(left, right))
		},
	)
	chosen = chosen[:min(len(chosen), cssPrinterWitnessesRun)]
	slices.Sort(chosen)
	return chosen
}

func cssPrinterMutantShard(lines []string, variant, modeIndex int, ids []int) cssModeShard {
	unit := cssModeShard{mode: cssPrinterModes[modeIndex], mutant: variant}
	group := (variant+1)*2 + modeIndex
	for _, id := range cssPrinterChosenWitnesses(lines, ids) {
		unit.cases = append(unit.cases, cssCase{group*len(lines) + id, lines[id]})
	}
	return unit
}

// cssModeUnion holds the plan exact: every case in both modes exactly once across the unmutated shards, each by its
// hash owner, and each mutant shard in each mode exactly its chosen witnesses, from a witness set that isn't empty
// and lies inside the corpus.
func cssModeUnion(lines []string, plan []cssModeShard, witnesses [][][]int) error {
	if len(witnesses) != len(printerMutants) {
		return fmt.Errorf("witnesses for %d printer mutants, want %d", len(witnesses), len(printerMutants))
	}
	if len(plan) != testCssPrinterAgreesWithGoShards {
		return fmt.Errorf("enumerated %d printer shards, declared %d", len(plan), testCssPrinterAgreesWithGoShards)
	}
	var units [][]cssCase
	for index, unit := range plan[:2*cssPrinterPartitions] {
		group := index / cssPrinterPartitions
		if unit.mutant != -1 || unit.mode != cssPrinterModes[group] {
			return fmt.Errorf("incorrect mode/check group in shard %d", index)
		}
		for _, cssCase := range unit.cases {
			if cssCase.id/len(lines) != group ||
				cssPrinterOwner(cssCase.line, cssPrinterPartitions) != index%cssPrinterPartitions {
				return fmt.Errorf("incorrect case owner in shard %d", index)
			}
		}
		units = append(units, unit.cases)
	}
	if cssUnionError := cssUnion(
		append(append([]string{}, lines...), lines...),
		units,
		2*cssPrinterPartitions,
	); cssUnionError != nil {
		return cssUnionError
	}
	for offset, unit := range plan[2*cssPrinterPartitions:] {
		index := 2*cssPrinterPartitions + offset
		variant, modeIndex := offset/2, offset%2
		if unit.mutant != variant || unit.mode != cssPrinterModes[modeIndex] {
			return fmt.Errorf("incorrect mutant/mode in shard %d", index)
		}
		ids := witnesses[variant][modeIndex]
		if witnessError := cssPrinterWitnessError(printerMutants[variant].name, unit.mode, ids); witnessError != nil {
			return witnessError
		}
		for _, id := range ids {
			if id < 0 || id >= len(lines) {
				return fmt.Errorf(
					"mutant %d's %s witness %d is not in the corpus of %d",
					variant,
					unit.mode,
					id,
					len(lines),
				)
			}
		}
		ids = cssPrinterChosenWitnesses(lines, ids)
		group := (variant+1)*2 + modeIndex
		seen := map[int]bool{}
		for _, cssCase := range unit.cases {
			id := cssCase.id - group*len(lines)
			if cssCase.id < 0 || cssCase.id/len(lines) != group || seen[id] || lines[id] != cssCase.line {
				return fmt.Errorf("incorrect, repeated or foreign case %d in mutant shard %d", cssCase.id, index)
			}
			seen[id] = true
		}
		for _, id := range ids {
			if !seen[id] {
				return fmt.Errorf("mutant shard %d is missing chosen witness case %d", index, id)
			}
		}
		if len(seen) != len(ids) {
			return fmt.Errorf("mutant shard %d holds %d cases, its chosen witnesses are %d", index, len(seen), len(ids))
		}
	}
	return nil
}

// cssPrinterAllWitnesses reads every mutant's witness product.
func cssPrinterAllWitnesses(test *testing.T) [][][]int {
	test.Helper()
	var witnesses [][][]int
	for variant := range printerMutants {
		witnesses = append(witnesses, cssPrinterWitnesses(test, variant))
	}
	return witnesses
}

func TestCssPrinterShardingCatchesDisagreement(test *testing.T) {
	test.Parallel()
	lines := cssPrinterCorpusLines(test)
	witnesses := cssPrinterAllWitnesses(test)
	plan := cssModePlan(lines, witnesses)
	if cssModeUnionError := cssModeUnion(lines, plan, witnesses); cssModeUnionError != nil {
		test.Fatal(cssModeUnionError)
	}
	planted := 0
	var caught []string
	for id, unit := range plan {
		var want strings.Builder
		var got strings.Builder
		for _, cssCase := range unit.cases {
			fmt.Fprintf(&want, "case %d\n%s\n", cssCase.id, cssCase.line)
			line := cssCase.line
			if cssCase.id == planted {
				line = "planted disagreement"
			}
			fmt.Fprintf(&got, "case %d\n%s\n", cssCase.id, line)
		}
		if cssAgreement(run{stdout: []byte(got.String())}, want.String()) != nil {
			caught = append(caught, fmt.Sprintf("shard-%03d", id))
		}
	}
	if len(caught) != 1 || caught[0] != fmt.Sprintf("shard-%03d", cssPrinterOwner(lines[0], cssPrinterPartitions)) {
		test.Fatalf("planted mode/case %d caught by %v, want exactly its hash owner", planted, caught)
	}
	test.Logf("planted disagreement mode/case %d caught exactly by %s", planted, caught[0])
	owner := cssPrinterOwner(lines[0], cssPrinterPartitions)
	mutantShard := 2 * cssPrinterPartitions
	foreign := 0
	for slices.Contains(witnesses[0][0], foreign) {
		foreign++
	}
	for _, broken := range []struct {
		name  string
		shard int
		edit  func([]cssCase) []cssCase
	}{
		{"repeated case", owner, func(cases []cssCase) []cssCase { return append(cases, cases[0]) }},
		{"missing case", owner, func(cases []cssCase) []cssCase { return cases[1:] }},
		{"repeated mutant case", mutantShard, func(cases []cssCase) []cssCase { return append(cases, cases[0]) }},
		{"mutant shard missing a witness", mutantShard, func(cases []cssCase) []cssCase { return cases[1:] }},
		{"mutant shard with a case that isn't a witness", mutantShard, func(cases []cssCase) []cssCase {
			return append(cases, cssCase{2*len(lines) + foreign, lines[foreign]})
		}},
	} {
		plan := cssModePlan(lines, witnesses)
		plan[broken.shard].cases = broken.edit(plan[broken.shard].cases)
		if cssModeUnion(lines, plan, witnesses) == nil {
			test.Fatalf("%s accepted", broken.name)
		}
	}
	empty := [][][]int{witnesses[0], witnesses[1], {{}, witnesses[2][1]}}
	if cssModeUnionError := cssModeUnion(
		lines,
		cssModePlan(lines, empty),
		empty,
	); cssModeUnionError == nil || !strings.Contains(cssModeUnionError.Error(), "differs from Go nowhere") {
		test.Fatalf("an empty witness set read as %v", cssModeUnionError)
	}
}

// moveTree moves a directory into a product. The port's copy lives under t.TempDir() and the product
// under the build cache, which can be different filesystems on a pool instance, where os.Rename fails
// with "invalid cross-device link". There it copies the tree instead, files, directories and symbolic
// links alike.
func moveTree(source, destination string) error {
	if renameError := os.Rename(source, destination); renameError == nil {
		return nil
	}
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativePathError := filepath.Rel(source, path)
		if relativePathError != nil {
			return relativePathError
		}
		target := filepath.Join(destination, relative)
		info, infoError := entry.Info()
		if infoError != nil {
			return infoError
		}
		switch {
		case entry.IsDir():
			return os.MkdirAll(target, info.Mode().Perm())
		case entry.Type()&fs.ModeSymlink != 0:
			link, readLinkError := os.Readlink(path)
			if readLinkError != nil {
				return readLinkError
			}
			return os.Symlink(link, target)
		default:
			data, readError := os.ReadFile(path)
			if readError != nil {
				return readError
			}
			return os.WriteFile(target, data, info.Mode().Perm())
		}
	})
}
