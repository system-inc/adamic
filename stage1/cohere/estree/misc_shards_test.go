package estree

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/stage1/cohere/estree/oracles"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/buildcache"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/toolchain"
)

// Fixed shard counts have headroom for corpus growth, including empty shards.
// Assignment hashes a repository-relative case key, never its enumeration position.
// miscPlan validates the live union even when only some shards are selected.
func miscPlan(ids []string, count int) ([][]int, error) {
	if count < 1 || len(ids) == 0 {
		return nil, fmt.Errorf("%d cases cannot enumerate %d shards", len(ids), count)
	}
	shards := make([][]int, count)
	expected := make(map[string]bool, len(ids))
	for i, id := range ids {
		if id == "" || expected[id] {
			return nil, fmt.Errorf("empty or repeated case id %q", id)
		}
		expected[id] = true
		shard := miscShard(id, count)
		shards[shard] = append(shards[shard], i)
	}
	seen := make(map[string]bool, len(ids))
	total := 0
	for _, shard := range shards {
		for _, i := range shard {
			id := ids[i]
			if !expected[id] || seen[id] {
				return nil, fmt.Errorf("unexpected or repeated case %q", id)
			}
			seen[id] = true
			total++
		}
	}
	if len(shards) != count || total != len(ids) || len(seen) != len(expected) {
		return nil, fmt.Errorf("shard union differs: shards=%d cases=%d unique=%d", len(shards), total, len(seen))
	}
	for id := range expected {
		if !seen[id] {
			return nil, fmt.Errorf("missing case %q", id)
		}
	}
	return shards, nil
}

func miscIDs(prefix string, cases []string) []string {
	ids := make([]string, len(cases))
	for i, text := range cases {
		// A generated case keeps its identity even when another is inserted before it.
		ids[i] = fmt.Sprintf("%s:source-%x", prefix, sha256.Sum256([]byte(text)))
	}
	return ids
}

// ADAMIC_TEST_SHARD=i/n selects shard indexes congruent to i modulo n.
// Unset runs every shard. Each leaf retains every implementation for its cases.
func miscRunShards(test *testing.T, count int, ids []string, check func(*testing.T, int)) {
	test.Helper()
	shards, err := miscPlan(ids, count)
	if err != nil {
		test.Fatal(err)
	}
	selected, boxes := 0, 1
	if value := os.Getenv("ADAMIC_TEST_SHARD"); value != "" {
		parts := strings.Split(value, "/")
		if len(parts) != 2 {
			test.Fatalf("invalid ADAMIC_TEST_SHARD %q", value)
		}
		selected, err = strconv.Atoi(parts[0])
		if err != nil {
			test.Fatal(err)
		}
		boxes, err = strconv.Atoi(parts[1])
		if err != nil || boxes < 1 || boxes > count || selected < 0 || selected >= boxes {
			test.Fatalf("invalid ADAMIC_TEST_SHARD %q", value)
		}
	}
	test.Logf("union: %d cases, %d unique ids, %d shards", len(ids), len(ids), len(shards))
	for shard, indexes := range shards {
		if shard%boxes != selected {
			continue
		}
		test.Run(fmt.Sprintf("shard-%03d", shard), func(test *testing.T) {
			test.Parallel()
			for _, i := range indexes {
				check(test, i)
			}
		})
	}
}

func miscCompare(want, got []byte, mutant bool) error {
	diff := firstDifference(want, got)
	if mutant {
		if diff == "" {
			return fmt.Errorf("mutant survived")
		}
		return nil
	}
	if diff != "" {
		return fmt.Errorf("%s", diff)
	}
	return nil
}

// Re-execute this tiny proof test, driving the same planner, parallel runner and
// checker as the real test. Exactly one planted case must fail exactly its leaf.
func miscPlantedProof(test *testing.T, count int, ids []string, check func(bool) error) {
	test.Helper()
	planted := len(ids) - 1
	marker := "ADAMIC_ESTREE_MISC_PROOF"
	if os.Getenv(marker) == test.Name() {
		miscRunShards(test, count, ids, func(test *testing.T, i int) {
			if err := check(i == planted); err != nil {
				test.Fatal(err)
			}
		})
		return
	}
	command := exec.Command(os.Args[0], "-test.run=^"+test.Name()+"$", "-test.v", "-test.timeout=20s")
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "ADAMIC_TEST_SHARD=") && !strings.HasPrefix(value, marker+"=") {
			command.Env = append(command.Env, value)
		}
	}
	command.Env = append(command.Env, marker+"="+test.Name())
	output, err := command.CombinedOutput()
	leaf := fmt.Sprintf("%s/shard-%03d", test.Name(), miscShard(ids[planted], count))
	if err == nil ||
		bytes.Count(output, []byte("--- FAIL: "+test.Name()+"/shard-")) != 1 ||
		!bytes.Contains(output, []byte("--- FAIL: "+leaf+" ")) {
		test.Fatalf("planted failure must be caught only by %s: exit=%v\n%s", leaf, err, output)
	}
	test.Logf("planted case %s caught only by %s", ids[planted], leaf)
}

func miscOracle(test *testing.T) string {
	test.Helper()
	start := time.Now()
	path := goOracle(test)
	test.Logf("build Go oracle: %.6fs", time.Since(start).Seconds())
	return path
}

// Product directories are read-only after publication; all leaves share them.
func miscBuild(test *testing.T, path string) (string, string) {
	test.Helper()
	product := func(directory string) error {
		program, err := load.Load([]string{path})
		if err != nil {
			return err
		}
		lowered, err := lower.Lower(context.Background(), program)
		if err != nil {
			return err
		}
		if err := native.Build(
			native.C(lowered),
			filepath.Join(directory, "port"),
			native_runtime.Options{Sanitize: true},
		); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(directory, "port.mjs"), []byte(javascript.JavaScript(lowered)), 0644)
	}
	start := time.Now()
	flags := append([]string{"main=" + path}, native_runtime.Flags(native_runtime.Options{Sanitize: true})...)
	for _, name := range []string{"ADAMIC_NATIVE_SPLIT", "CPATH", "C_INCLUDE_PATH", "LIBRARY_PATH", "SDKROOT"} {
		flags = append(flags, name+"="+os.Getenv(name))
	}
	directory := buildcache.Product(test, buildcache.Inputs{
		Name:  "estree-misc-sanitized-emitted",
		Files: []string{"internal", "bridge", "go.mod", "stage1/typescript", "stage1/cohere/estree"},
		Flags: flags,
		// The compiler this build runs is keyed by its sources (Files) and the Go release, never by this test binary's
		// bytes, which differ wherever it was built, so Workshop's product and a runner's ask are one key (#nm31pcn).
		Toolchain: []string{
			runtime.Version(),
			buildcache.CompilerReport("clang"),
			buildcache.Tool("clang", "-v"),
			miscArchiverTool(),
			buildcache.Tool("ld", "--version"),
		},
	}, product)
	test.Logf("build lowered/sanitized/emitted products: %.6fs", time.Since(start).Seconds())
	return filepath.Join(directory, "port"), filepath.Join(directory, "port.mjs")
}

// CPU includes this test process and all completed child processes.
func miscCPU() float64 {
	var self, child syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &self); err != nil {
		panic(err)
	}
	if err := syscall.Getrusage(syscall.RUSAGE_CHILDREN, &child); err != nil {
		panic(err)
	}
	return float64(self.Utime.Sec+self.Stime.Sec+child.Utime.Sec+child.Stime.Sec) +
		float64(self.Utime.Usec+self.Stime.Usec+child.Utime.Usec+child.Stime.Usec)/1e6
}

func miscStart(test *testing.T) func() {
	start, cpu := time.Now(), miscCPU()
	test.Cleanup(func() { test.Logf("total CPU: %.6fs", miscCPU()-cpu) })
	return func() { test.Logf("setup wall: %.6fs", time.Since(start).Seconds()) }
}

func TestMiscShardUnionRejectsInvalidEnumeration(test *testing.T) {
	test.Parallel()
	for _, item := range []struct {
		ids   []string
		count int
	}{
		{[]string{"a", "a"}, 2}, {[]string{"a", ""}, 2}, {nil, 2}, {[]string{"a"}, 0},
	} {
		if _, err := miscPlan(item.ids, item.count); err == nil {
			test.Fatalf("invalid enumeration accepted: %+v", item)
		}
	}
}

func miscDigest(test *testing.T, path string) string {
	test.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		test.Fatal(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// These are TypeScript source mutants, not Go overlay builds.
func miscMutant(test *testing.T, file, from, to string) string {
	test.Helper()
	repo := root(test)
	inputs := buildcache.Inputs{
		Name:      "estree-misc-source-mutant",
		Files:     []string{"stage1/cohere/estree", "stage1/typescript"},
		Flags:     []string{repo, file, from, to},
		Toolchain: []string{runtime.Version()},
	}
	directory := buildcache.Product(test, inputs, func(directory string) error {
		files, err := filepath.Glob("*.ts")
		if err != nil {
			return err
		}
		found := false
		for _, name := range files {
			data, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			text := string(data)
			if name == file {
				found = true
				if strings.Count(text, from) != 1 {
					return fmt.Errorf("mutant anchor %q occurs %d times", from, strings.Count(text, from))
				}
				text = strings.Replace(text, from, to, 1)
			}
			text = strings.ReplaceAll(
				text,
				"'../../typescript/",
				"'"+filepath.ToSlash(filepath.Join(repo, "stage1/typescript"))+"/",
			)
			if err := os.WriteFile(filepath.Join(directory, name), []byte(text), 0644); err != nil {
				return err
			}
		}
		if !found {
			return fmt.Errorf("missing mutant source %s", file)
		}
		// The imports name this checkout; the product names it <repository> (#tqrqx60).
		return buildcache.RelativeFiles(directory)
	})
	return resolvedPort(test, directory, "main.ts")
}

type miscAnswer = oracles.ComparisonAnswer

// Cache reference outputs by the already-built oracle's bytes, not a hand-listed
// Go build key. Audit paths are discarded; only the status and canonical answer
// are inputs to the checks. All input bodies and filename extensions are keyed.
func miscAnswers(test *testing.T, oracle string, cases []boundedPortCase) []miscAnswer {
	inputs := make([]oracles.ComparisonInput, len(cases))
	for i, item := range cases {
		inputs[i] = oracles.ComparisonInput{ID: item.id, Text: item.text, Filename: item.filename, Audit: item.audit}
	}
	return oracles.CachedComparisonAnswers(test, oracle, inputs)
}

func miscTextAnswers(test *testing.T, oracle string, texts []string, extension string) []miscAnswer {
	cases := make([]boundedPortCase, len(texts))
	for i, text := range texts {
		cases[i] = boundedPortCase{id: fmt.Sprint(i), text: text, filename: "0000" + extension}
	}
	return miscAnswers(test, oracle, cases)
}

// Match native's archiver selection, including its GNU ar fallback.
func miscArchiverTool() string {
	compiler, err := toolchain.Path("clang")
	if err == nil {
		candidate := filepath.Join(filepath.Dir(compiler), "llvm-ar")
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			return buildcache.Tool(candidate, "--version")
		}
	}
	return buildcache.Tool("ar", "--version")
}

func miscShard(id string, count int) int {
	digest := sha256.Sum256([]byte(id))
	return int(binary.BigEndian.Uint64(digest[:8]) % uint64(count))
}

func TestMiscShardGrowthKeepsAssignments(test *testing.T) {
	test.Parallel()
	const shards = 32
	original := []string{
		"stage1/cohere/estree/z.input:0:audit",
		"stage1/cohere/estree/m.input:0:audit",
		"stage1/cohere/estree/exports_test.go:export:0",
	}
	original = append(original, miscIDs(
		"stage1/cohere/estree/exports_test.go:export",
		[]string{"@d export class C {}", "@d export default class C {}"},
	)...)
	before, err := miscPlan(original, shards)
	if err != nil {
		test.Fatal(err)
	}
	assignments := make(map[string]int)
	for shard, indexes := range before {
		for _, index := range indexes {
			assignments[original[index]] = shard
		}
	}
	// Insert a file before the existing paths, reorder them, and add a case in an
	// existing file. None of these operations may move any pre-existing case.
	grown := []string{
		"stage1/cohere/estree/a.input:0:audit",
		original[2],
		"stage1/cohere/estree/m.input:1:audit",
		original[1],
		original[0],
	}
	generated := miscIDs(
		"stage1/cohere/estree/exports_test.go:export",
		[]string{"new case", "@d export default class C {}", "@d export class C {}"},
	)
	grown = append(grown, generated...)
	after, err := miscPlan(grown, shards)
	if err != nil {
		test.Fatal(err)
	}
	seen := 0
	for shard, indexes := range after {
		for _, index := range indexes {
			if previous, exists := assignments[grown[index]]; exists {
				seen++
				if shard != previous {
					test.Fatalf("case %s moved from shard-%03d to shard-%03d", grown[index], previous, shard)
				}
			}
		}
	}
	if seen != len(original) {
		test.Fatal("growth lost an original case")
	}
}
