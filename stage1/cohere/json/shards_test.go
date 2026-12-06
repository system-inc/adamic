package json

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/stage1/cohere/json/oracles"
)

// Repository JSON grows independently of the pinned upstream corpus. Keep the
// bucket count fixed with headroom; names already encode repository-relative
// paths or generated case index and filename mode. Never hash list positions.
func jsonCaseShard(key string, count int) int {
	sum := sha256.Sum256([]byte(key))
	return int(binary.BigEndian.Uint64(sum[:8]) % uint64(count))
}

// Pack cases by hash bucket for existing range consumers. Packed offsets may
// move as files are added; each case's owning bucket never does. Empty buckets
// remain real units, so the static census does not depend on corpus size.
func jsonHashShards(cases []textCase, count int) []nativeChunk {
	sort.Slice(cases, func(left, right int) bool {
		leftShard, rightShard := jsonCaseShard(cases[left].Name, count), jsonCaseShard(cases[right].Name, count)
		if leftShard != rightShard {
			return leftShard < rightShard
		}
		return cases[left].Name < cases[right].Name
	})
	shards := make([]nativeChunk, count)
	offset := 0
	for bucket := range shards {
		start := offset
		for offset < len(cases) && jsonCaseShard(cases[offset].Name, count) == bucket {
			offset++
		}
		shards[bucket] = nativeChunk{start: start, end: offset}
	}
	return shards
}

// Literal-generated boundary controls are fixed by their test's source. Only
// those controls use contiguous ranges; the growing repository uses hashes.
// Bound both case count and text bytes; oversized corpus files stand alone.
// These are deterministic bounds, never selected from run-time measurements.
func jsonPortShards(cases []textCase) []nativeChunk {
	var shards []nativeChunk
	for start := 0; start < len(cases); {
		end, bytes := start, 0
		for end < len(cases) && end-start < 16 {
			size := len(cases[end].Text)
			if end > start && bytes+size > 128*1024 {
				break
			}
			bytes += size
			end++
		}
		shards = append(shards, nativeChunk{start: start, end: end})
		start = end
	}
	return shards
}

func jsonPortUnion(cases []textCase, shards []nativeChunk) error {
	expected := make(map[string]textCase, len(cases))
	for _, item := range cases {
		if _, exists := expected[item.Name]; exists {
			return fmt.Errorf("unsplit enumeration repeats case id %q", item.Name)
		}
		expected[item.Name] = item
	}
	seen := make(map[string]bool, len(cases))
	count := 0
	for ordinal, shard := range shards {
		if shard.start < 0 || shard.end > len(cases) || shard.end < shard.start {
			return fmt.Errorf("shard-%04d invalid range [%d:%d]", ordinal, shard.start, shard.end)
		}
		for _, item := range cases[shard.start:shard.end] {
			if seen[item.Name] {
				return fmt.Errorf("shard-%04d repeats case id %q", ordinal, item.Name)
			}
			if want, exists := expected[item.Name]; !exists || want != item {
				return fmt.Errorf("shard-%04d unexpected case id %q", ordinal, item.Name)
			}
			seen[item.Name] = true
			count++
		}
	}
	if count != len(cases) {
		return fmt.Errorf("shard union has %d cases, unsplit enumeration has %d", count, len(cases))
	}
	for id := range expected {
		if !seen[id] {
			return fmt.Errorf("shard union missing case id %q", id)
		}
	}
	return nil
}

func jsonPortSelection(value string) (int, int, error) {
	if value == "" {
		return 0, 1, nil
	}
	parts := strings.Split(value, "/")
	if len(parts) == 2 {
		index, indexError := strconv.Atoi(parts[0])
		count, countError := strconv.Atoi(parts[1])
		if indexError == nil && countError == nil && count > 0 && index >= 0 && index < count {
			return index, count, nil
		}
	}
	return 0, 0, fmt.Errorf("ADAMIC_TEST_SHARD=%q: expected zero-based i/n with 0 <= i < n", value)
}

func TestJsonPortShardUnion(test *testing.T) {
	test.Parallel()
	cases := make([]textCase, 39)
	for index := range cases {
		cases[index] = textCase{Name: fmt.Sprintf("case-%d.json", index), Text: "{}"}
	}
	cases[17].Text = strings.Repeat(" ", 128*1024+1)
	shards := jsonPortShards(cases)
	if jsonPortUnionError := jsonPortUnion(cases, shards); jsonPortUnionError != nil {
		test.Fatal(jsonPortUnionError)
	}
	for _, mutant := range []struct {
		name   string
		shards []nativeChunk
	}{
		{"missing", shards[1:]},
		{"repeated", append(append([]nativeChunk(nil), shards...), shards[0])},
		{"out of bounds", []nativeChunk{{start: 0, end: len(cases) + 1}}},
	} {
		test.Run(mutant.name, func(test *testing.T) {
			test.Parallel()
			if jsonPortUnionError := jsonPortUnion(cases, mutant.shards); jsonPortUnionError == nil {
				test.Fatal("invalid union survived")
			}
		})
	}
	for _, value := range []string{"0/0", "-1/2", "2/2", "bad", "0/2/3"} {
		if _, _, jsonPortSelectionError := jsonPortSelection(value); jsonPortSelectionError == nil {
			test.Fatalf("invalid selector %q survived", value)
		}
	}
	for boxes := 1; boxes <= 7; boxes++ {
		seen := make([]int, len(shards))
		for box := 0; box < boxes; box++ {
			index, shardCount, jsonPortSelectionError := jsonPortSelection(fmt.Sprintf("%d/%d", box, boxes))
			if jsonPortSelectionError != nil {
				test.Fatal(jsonPortSelectionError)
			}
			for ordinal := range shards {
				if ordinal%shardCount == index {
					seen[ordinal]++
				}
			}
		}
		for ordinal, count := range seen {
			if count != 1 {
				test.Fatalf("shard-%04d assigned %d times", ordinal, count)
			}
		}
	}
}

func TestJsonPortShardDisagreement(test *testing.T) {
	test.Parallel()
	cases := make([]textCase, 33)
	answers := make([]answer, 33)
	for index := range cases {
		cases[index] = textCase{Name: fmt.Sprintf("case-%d.json", index), Text: "{}"}
		answers[index] = answer{Output: "{}"}
	}
	const plantedKey = "case-17.json"
	shards := jsonHashShards(cases, 2048)
	if jsonPortUnionError := jsonPortUnion(cases, shards); jsonPortUnionError != nil {
		test.Fatal(jsonPortUnionError)
	}
	caught := 0
	for ordinal, shard := range shards {
		name := fmt.Sprintf("shard-%04d", ordinal)
		if shard.start == shard.end {
			continue
		}
		_, expected := protocol(cases[shard.start:shard.end], answers[shard.start:shard.end])
		observed := append([]answer(nil), answers[shard.start:shard.end]...)
		holds := false
		for index, item := range cases[shard.start:shard.end] {
			if item.Name == plantedKey {
				holds = true
				observed[index].Output = "{X}"
			}
		}
		_, got := protocol(cases[shard.start:shard.end], observed)
		mismatchError := comparisonError(name, run{stdout: []byte(got)}, expected, cases[shard.start:shard.end])
		if (mismatchError != nil) != holds {
			test.Fatalf("%s planted case ownership disagrees with comparison: %v", name, mismatchError)
		}
		if mismatchError != nil {
			caught++
			if !strings.Contains(mismatchError.Error(), name) || !strings.Contains(mismatchError.Error(), plantedKey) {
				test.Fatalf("missing shard or case name: %v", mismatchError)
			}
			test.Logf("caught planted disagreement only in %s: %v", name, mismatchError)
		}
	}
	if caught != 1 {
		test.Fatalf("planted disagreement caught by %d shards", caught)
	}
}

// Decode the Go driver's escaped protocol for optional per-case calibration.
func jsonPortAnswers(protocol string, count int) ([]answer, error) {
	return oracles.ParseAnswers(protocol, count)
}

func TestJsonHashShardsStayStable(test *testing.T) {
	test.Parallel()
	const count = 2048
	original := []textCase{
		{"repo/a.json", "{}"},
		{"repo/b.json", "[]"},
		{"generated/17/probe.json", "null"},
		{"generated/17/package.json", "null"},
	}
	owners := func(cases []textCase) map[string]int {
		before := append([]textCase(nil), cases...)
		shards := jsonHashShards(cases, count)
		if len(shards) != count {
			test.Fatal("static bucket count moved")
		}
		expected := map[string]textCase{}
		for _, item := range before {
			expected[item.Name] = item
		}
		for _, item := range cases {
			if expected[item.Name] != item {
				test.Fatal("packing changed a case")
			}
		}
		if jsonPortUnionError := jsonPortUnion(cases, shards); jsonPortUnionError != nil {
			test.Fatal(jsonPortUnionError)
		}
		result := map[string]int{}
		for bucket, shard := range shards {
			for _, textCase := range cases[shard.start:shard.end] {
				result[textCase.Name] = bucket
			}
		}
		return result
	}
	baseline := owners(append([]textCase(nil), original...))
	grown := []textCase{
		{"aaa/new.json", "true"},
		original[3],
		original[1],
		original[0],
		original[2],
		{"zzz/new.json", "false"},
	}
	assigned := owners(grown)
	for key, bucket := range baseline {
		if assigned[key] != bucket {
			test.Fatalf("adding/reordering moved %s from shard-%04d to shard-%04d", key, bucket, assigned[key])
		}
	}
	// A lost or repeated case must still fail even with empty hash buckets.
	packed := append([]textCase(nil), original...)
	shards := jsonHashShards(packed, count)
	for index, shard := range shards {
		if shard.start == shard.end {
			continue
		}
		missing := append([]nativeChunk(nil), shards...)
		missing[index].end = missing[index].start
		if jsonPortUnion(packed, missing) == nil {
			test.Fatal("lost case survived")
		}
		repeated := append(append([]nativeChunk(nil), shards...), shard)
		if jsonPortUnion(packed, repeated) == nil {
			test.Fatal("repeated case survived")
		}
		break
	}
}

// Every top shard has one agreement test, bound to its own ordinal, so every case has exactly one owner, whose
// sanitized run is also its leak check. A wrapper lost, repeated or bound to another ordinal fails here.
func TestEveryTopShardHasAnAgreementTest(test *testing.T) {
	test.Parallel()
	for _, family := range []struct{ file, prefix, helper string }{
		{"top_portmatchesgocohere_test.go", "TestPortMatchesGoCohere_", "jsonPortTopShard"},
	} {
		tree, parseFileError := parser.ParseFile(token.NewFileSet(), family.file, nil, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		bound := map[int]bool{}
		for _, declaration := range tree.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || !strings.HasPrefix(function.Name.Name, family.prefix) {
				continue
			}
			ordinal, parseError := strconv.Atoi(strings.TrimPrefix(function.Name.Name, family.prefix))
			if parseError != nil || len(function.Body.List) != 2 {
				test.Fatalf("%s: not a generated wrapper", function.Name.Name)
			}
			statement, isStatement := function.Body.List[1].(*ast.ExprStmt)
			if !isStatement {
				test.Fatalf("%s: not a generated wrapper", function.Name.Name)
			}
			call, ok := statement.X.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				test.Fatalf("%s: not a generated wrapper", function.Name.Name)
			}
			helper, _ := call.Fun.(*ast.Ident)
			literal, _ := call.Args[1].(*ast.BasicLit)
			if helper == nil ||
				helper.Name != family.helper ||
				literal == nil ||
				literal.Value != strconv.Itoa(ordinal) ||
				bound[ordinal] {
				test.Fatalf("%s is bound to another helper or ordinal, or repeated", function.Name.Name)
			}
			bound[ordinal] = true
		}
		if len(bound) != testPortMatchesGoCohereShards {
			test.Fatalf("%s: %d of %d shards have a test", family.file, len(bound), testPortMatchesGoCohereShards)
		}
	}
}
