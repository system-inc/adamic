package json

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/build_cache"

	"github.com/system-inc/adamic/stage1/cohere/json/oracles"
)

// jsonPortInventoryKey is the corpus's largest case, 17.5 MB, about 17 s of one core's work across the five sides
// (its sanitized run 10.8 s, Golem, Oct 14). Hashed into _0760 with a 3 KB case, it was json#20/28's long pole, and
// under the unit's 8-way contention its own run reached 77.6 s of the 90 s (#21kptp1). One case doesn't split, so it
// runs as class order's does: alone in the unit, before the parallel shards resume (dedicated_test.go).
const jsonPortInventoryKey = "stage1/cohere/lint/inventory/inventory.json"

// jsonPortDedicatedKeys are the cases taken out of the hash buckets, each owned by tests of its own: class order's
// parts (oracles.ClassOrderParts, explicit repository-relative keys, so ownership stays stable as the corpus grows),
// the inventory's, and eight heavy cases each split between three parallel tests (dedicated_test.go). Taking one out
// moves no other case: a bucket is chosen by the case's own key.
var jsonPortDedicatedKeys = append(slices.Clone(oracles.ClassOrderParts),
	jsonPortInventoryKey,
	jsonPortDefaultContractsKey,
	jsonPortVerdictSelectionKey,
	jsonPortAnyReturnsInspectionKey,
	jsonPortCensusSitesKey,
	jsonPortDiscriminantWritesKey,
	jsonPortPredicatesReportKey,
	jsonPortParserCasesKey,
	jsonPortCacheLocalRootsKey,
)

func jsonPortDedicatedPartition(all []textCase) (ordinary []textCase, shards []nativeChunk, dedicated []textCase) {
	for _, item := range all {
		if slices.Contains(jsonPortDedicatedKeys, item.Name) {
			dedicated = append(dedicated, item)
		} else {
			ordinary = append(ordinary, item)
		}
	}
	shards = jsonHashShards(ordinary, testPortMatchesGoCohereShards)
	return
}

// jsonPortClassOrderCases are class order's parts in the order cohere reads them, each the dedicated case of its name;
// a part the corpus lacks is missing from the list.
func jsonPortClassOrderCases(dedicated []textCase) []textCase {
	var items []textCase
	for _, part := range oracles.ClassOrderParts {
		items = append(items, jsonPortDedicatedCase(dedicated, part)...)
	}
	return items
}

// jsonPortDedicatedCase is the dedicated case named key as a list of one, or an empty list where the corpus lacks it.
func jsonPortDedicatedCase(dedicated []textCase, key string) []textCase {
	var items []textCase
	for _, item := range dedicated {
		if item.Name == key {
			items = append(items, item)
		}
	}
	return items
}

func jsonPortDedicatedUnion(all, ordinary []textCase, shards []nativeChunk, dedicated []textCase) error {
	named := map[string]bool{}
	for _, item := range dedicated {
		if named[item.Name] {
			return fmt.Errorf("duplicate dedicated case %s", item.Name)
		}
		named[item.Name] = true
	}
	combined := append(append([]textCase(nil), ordinary...), dedicated...)
	owners := append([]nativeChunk(nil), shards...)
	for index := range dedicated {
		owners = append(owners, nativeChunk{start: len(ordinary) + index, end: len(ordinary) + index + 1})
	}
	if jsonPortUnionError := jsonPortUnion(combined, owners); jsonPortUnionError != nil {
		return jsonPortUnionError
	}
	if len(combined) != len(all) {
		return fmt.Errorf("dedicated union has %d of %d cases", len(combined), len(all))
	}
	expected := make(map[string]textCase, len(all))
	for _, item := range all {
		if _, exists := expected[item.Name]; exists {
			return fmt.Errorf("duplicate input %s", item.Name)
		}
		expected[item.Name] = item
	}
	for index, item := range combined {
		if want, exists := expected[item.Name]; !exists || want != item {
			return fmt.Errorf("dedicated union changed %s", item.Name)
		}
		if index < len(ordinary) && slices.Contains(jsonPortDedicatedKeys, item.Name) {
			return fmt.Errorf("dedicated case %s retained in ordinary shard", item.Name)
		}
		if index >= len(ordinary) && !slices.Contains(jsonPortDedicatedKeys, item.Name) {
			return fmt.Errorf("unexpected dedicated case %s", item.Name)
		}
	}
	return nil
}

// jsonClassOrderAnswerInputs keys the Go oracle's answer to the class-order parts by the oracle binary's bytes and each
// part's, so a different oracle or a changed fixture is a different product. The binary's digest is stricter than the
// oracle product's key: an oracle rebuilt to the same bytes keeps the answer, which is the same answer.
func jsonClassOrderAnswerInputs(oracle []byte, items []textCase) build_cache.Inputs {
	cases := make([]oracles.ComparisonCase, len(items))
	for index, item := range items {
		cases[index] = oracles.ComparisonCase(item)
	}
	return oracles.ClassOrderAnswerInputs(oracle, cases)
}

// buildJSONClassOrderAnswer runs the Go oracle once over the class-order case, as _000 runs it live: the product holds
// the case it was asked (cases.txt) and its answer (answer.txt).

// jsonClassOrderAnswerProduct is the Go oracle's answer to the class-order case, built once and read by the two
// sanitizer passes, which compare against it instead of running the oracle and release again (#f42kzjr).
func jsonClassOrderAnswerProduct(test *testing.T) string { return oracles.ClassOrderAnswer(test) }

func TestProduct_JsonFindsClassOrderAnswer(test *testing.T) {
	test.Parallel()
	jsonClassOrderAnswerProduct(test)
}

// The answer's key moves with the oracle's bytes and with the case's, and with nothing else it was given.
func TestJsonClassOrderAnswerKey(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	key := func(oracle string, items ...textCase) string {
		declared, keyError := build_cache.Key(root, jsonClassOrderAnswerInputs([]byte(oracle), items))
		if keyError != nil {
			test.Fatal(keyError)
		}
		return declared
	}
	item := textCase{Name: oracles.ClassOrderParts[0], Text: `[{"classes":"b a"}]`}
	base := key("oracle binary", item)
	if again := key("oracle binary", item); again != base {
		test.Fatalf("the same oracle and case keyed %s and %s", base[:12], again[:12])
	}
	if moved := key("oracle binary rebuilt", item); moved == base {
		test.Fatalf("a different oracle binary kept the key %s", base[:12])
	}
	if moved := key("oracle binary", textCase{Name: item.Name, Text: item.Text + " "}); moved == base {
		test.Fatalf("a changed case kept the key %s", base[:12])
	}
	if moved := key("oracle binary", textCase{Name: "elsewhere.json", Text: item.Text}); moved == base {
		test.Fatalf("a renamed case kept the key %s", base[:12])
	}
	if moved := key("oracle binary", item, textCase{Name: oracles.ClassOrderParts[1], Text: item.Text}); moved == base {
		test.Fatalf("a second part kept the key %s", base[:12])
	}
}

// jsonClassOrderSide is the one side a class-order test runs over the fixture, each held to the stored Go answer.
type jsonClassOrderSide int

const (
	jsonClassOrderGo jsonClassOrderSide = iota
	jsonClassOrderSanitized
	jsonClassOrderRelease
	jsonClassOrderNode
	jsonClassOrderJavaScript
)

// jsonClassOrderSides are every side, each owned by one TestPortMatchesGoCohereClassOrder_ test
// (TestJsonDedicatedShardOwnership reads which).
var jsonClassOrderSides = []jsonClassOrderSide{
	jsonClassOrderGo,
	jsonClassOrderSanitized,
	jsonClassOrderRelease,
	jsonClassOrderNode,
	jsonClassOrderJavaScript,
}

func jsonPortClassOrderRun(test *testing.T, side jsonClassOrderSide) {
	test.Helper()
	setup := time.Now()
	portMatchesPrepare(test)
	all, _ := jsonTopCorpus(test)
	ordinary, shards, dedicated := jsonPortDedicatedPartition(all)
	if jsonPortDedicatedUnionError := jsonPortDedicatedUnion(
		all,
		ordinary,
		shards,
		dedicated,
	); jsonPortDedicatedUnionError != nil {
		test.Fatal(jsonPortDedicatedUnionError)
	}
	items := jsonPortClassOrderCases(dedicated)
	if len(items) != len(oracles.ClassOrderParts) {
		test.Fatalf(
			"class-order parts in the corpus: %d, want each of the %d once",
			len(items),
			len(oracles.ClassOrderParts),
		)
	}
	stored := jsonClassOrderAnswerProduct(test)
	test.Logf(
		"shared setup: %.3fs; exact union: %d ordinary + %d dedicated",
		time.Since(setup).Seconds(),
		len(ordinary),
		len(dedicated),
	)
	deadline := portMatchesDeadline(test.Name())
	defer deadline.Stop()
	start := time.Now()
	input, _ := protocol(items, make([]answer, len(items)))
	path := filepath.Join(test.TempDir(), "cases.txt")
	if writeError := os.WriteFile(path, []byte(input), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	// _000 runs the Go oracle live and holds the stored answer to it, so every other side, which compares against the
	// stored answer, compares against the oracle. Each side is a test of its own: _000 ran the oracle, release, Node
	// and the JavaScript backend one after another, 53.1 s of its 60.5 s on Adam at load 52 (Oct 27), and went red.
	switch side {
	case jsonClassOrderGo:
		reference := execute(test, nil, portMatchesShared.oracle, "--cases", path)
		if reference.exitCode != 0 || len(reference.stderr) != 0 {
			test.Fatalf("Go oracle: exit %d stderr %s", reference.exitCode, reference.stderr)
		}
		live := string(reference.stdout)
		if _, jsonPortAnswersError := jsonPortAnswers(live, len(items)); jsonPortAnswersError != nil {
			test.Fatal(jsonPortAnswersError)
		}
		if stored != live {
			test.Fatal("the stored class-order Go answer differs from the Go oracle's live answer")
		}
	case jsonClassOrderRelease:
		compare(test, "release", execute(test, nil, portMatchesShared.release, "--cases", path), stored, items)
	case jsonClassOrderNode:
		compare(test, "Node", onNode(test, portMatchesShared.entry, "--cases", path), stored, items)
	case jsonClassOrderJavaScript:
		compare(test, "JavaScript backend", onNode(test, portMatchesShared.script, "--cases", path), stored, items)
	case jsonClassOrderSanitized:
		// One sanitized run: with LeakSanitizer on (Linux), it reports every ASan/UBSan error a detect_leaks=0 run
		// does, plus leaks, so the separate ASan/UBSan test that ran the case again is gone (#fqvxk72). Off Linux,
		// ASan/UBSan runs without leak detection and macOS's leaks --atExit checks release.
		label, options := "ASan/UBSan/LeakSanitizer", "ASAN_OPTIONS=detect_leaks=1"
		if runtime.GOOS != "linux" {
			label, options = "ASan/UBSan", "ASAN_OPTIONS=detect_leaks=0"
			result := execute(test, nil, "leaks", "--atExit", "--", portMatchesShared.release, "--cases", path)
			if result.exitCode != 0 {
				test.Fatalf("leaks: %s", result.stderr)
			}
		}
		began := time.Now()
		compare(
			test,
			label,
			execute(test, []string{options}, portMatchesShared.sanitized, "--cases", path),
			stored,
			items,
		)
		test.Logf("%s: %.3fs", label, time.Since(began).Seconds())
	default:
		test.Fatalf("class-order side %d is no side", side)
	}
	test.Logf("class order's %d parts: own work %.3fs", len(items), time.Since(start).Seconds())
}

// Class order's tests run sequentially, which go test finishes before it resumes any parallel test, so each has the
// unit to itself. The fixture's eight parts come to about 375 KB, where the one case they replace was 12 MB and its
// sanitizer pass took most of a 90 s deadline under contention, so their sides need the unit far less than they did;
// they stay sequential until their deadlines are measured again.
//
// Each sanitizer pass is one run of the parts and nothing else, against the stored Go answer (#f42kzjr): _001's one
// detect_leaks=1 run is its ASan/UBSan run too (#fqvxk72).

// Not parallel: runs before go test resumes the parallel shards.
func TestPortMatchesGoCohereClassOrder_000(test *testing.T) {
	jsonPortClassOrderRun(test, jsonClassOrderGo)
}

// Not parallel: runs before go test resumes the parallel shards.
func TestPortMatchesGoCohereClassOrder_001(test *testing.T) {
	jsonPortClassOrderRun(test, jsonClassOrderSanitized)
}

// Not parallel: runs before go test resumes the parallel shards.
func TestPortMatchesGoCohereClassOrder_002(test *testing.T) {
	jsonPortClassOrderRun(test, jsonClassOrderRelease)
}

// Not parallel: runs before go test resumes the parallel shards.
func TestPortMatchesGoCohereClassOrder_003(test *testing.T) {
	jsonPortClassOrderRun(test, jsonClassOrderNode)
}

// Not parallel: runs before go test resumes the parallel shards.
func TestPortMatchesGoCohereClassOrder_004(test *testing.T) {
	jsonPortClassOrderRun(test, jsonClassOrderJavaScript)
}

// Every dedicated case leaves the hash buckets and is owned exactly once: class order's parts by _000 to _004, one side
// each over all eight parts, inventory.json by TestPortMatchesGoCohereInventory, and each heavy case by its three
// parts, _000 to _002, which are the whole's sides between them (TestJsonPortPartsAreTheWhole). A planted
// disagreement in any is caught by exactly one owner.
func TestJsonDedicatedShardOwnership(test *testing.T) {
	test.Parallel()
	groups := [][]textCase{nil, {{Name: "small.json", Text: "{}"}}}
	all := []textCase{{Name: "small.json", Text: "{}"}}
	for _, key := range jsonPortDedicatedKeys {
		groups = append(groups, []textCase{{Name: key, Text: "{}"}})
		all = append(all, textCase{Name: key, Text: "[]"})
	}
	for _, group := range groups {
		ordinary, shards, dedicated := jsonPortDedicatedPartition(group)
		if jsonPortDedicatedUnionError := jsonPortDedicatedUnion(
			group,
			ordinary,
			shards,
			dedicated,
		); jsonPortDedicatedUnionError != nil {
			test.Fatal(jsonPortDedicatedUnionError)
		}
	}
	ordinary, shards, dedicated := jsonPortDedicatedPartition(all)
	if jsonPortDedicatedUnionError := jsonPortDedicatedUnion(
		all,
		ordinary,
		shards,
		dedicated,
	); jsonPortDedicatedUnionError != nil {
		test.Fatal(jsonPortDedicatedUnionError)
	}
	if len(dedicated) != len(jsonPortDedicatedKeys) || len(ordinary) != 1 {
		test.Fatal("wrong dedicated ownership")
	}
	owner := jsonCaseShard("small.json", testPortMatchesGoCohereShards)
	if shards[owner].end-shards[owner].start != 1 || ordinary[shards[owner].start].Name != "small.json" {
		test.Fatal("ordinary hash owner changed")
	}
	if jsonPortDedicatedUnionError := jsonPortDedicatedUnion(
		all,
		ordinary,
		shards,
		nil,
	); jsonPortDedicatedUnionError == nil {
		test.Fatal("missing dedicated cases survived")
	}
	if jsonPortDedicatedUnionError := jsonPortDedicatedUnion(
		all,
		ordinary,
		shards,
		dedicated[:1],
	); jsonPortDedicatedUnionError == nil {
		test.Fatal("a missing dedicated case survived")
	}
	if jsonPortDedicatedUnionError := jsonPortDedicatedUnion(
		all,
		ordinary,
		shards,
		append(dedicated, dedicated[0]),
	); jsonPortDedicatedUnionError == nil {
		test.Fatal("duplicate dedicated case survived")
	}
	// Agreement ownership includes each dedicated case exactly once: class order's _000 runs the Go oracle, release,
	// Node and the JavaScript backend, and its sanitizer pass compares against the stored answer; inventory.json's one
	// test runs all five sides; a heavy case's three parts run them between them, each against its own Go oracle run.
	owners := [][]textCase{}
	for _, shard := range shards {
		owners = append(owners, ordinary[shard.start:shard.end])
	}
	// Class order's parts have one owner between them, its five sides, which run the parts together in part order.
	owners = append(owners, jsonPortClassOrderCases(dedicated))
	for _, key := range jsonPortDedicatedKeys {
		if !slices.Contains(oracles.ClassOrderParts, key) {
			owners = append(owners, jsonPortDedicatedCase(dedicated, key))
		}
	}
	for _, key := range jsonPortDedicatedKeys {
		caught := 0
		for _, items := range owners {
			answers := make([]answer, len(items))
			_, want := protocol(items, answers)
			for index, item := range items {
				if item.Name == key {
					answers[index].Output = "planted disagreement"
				}
			}
			_, got := protocol(items, answers)
			if comparisonError("planted", run{stdout: []byte(got)}, want, items) != nil {
				caught++
			}
		}
		if caught != 1 {
			test.Fatalf("planted disagreement in %s caught by %d owners", key, caught)
		}
	}
	classOrder := jsonPortClassOrderCases(dedicated)
	for child := 0; child < 2; child++ {
		answers := make([]answer, len(classOrder))
		_, want := protocol(classOrder, answers)
		answers[0].Output = "planted disagreement"
		_, got := protocol(classOrder, answers)
		if comparisonError(fmt.Sprintf("child-%03d", child), run{stdout: []byte(got)}, want, classOrder) == nil {
			test.Fatalf("child %d missed planted failure", child)
		}
	}
	// Each owner in dedicated_test.go is bound by its source to its key and part, so an owner lost, repeated, or bound
	// to another case or part fails here: every dedicated case but class order's is run whole by one test or in its
	// three parts by three.
	constants := map[string]string{}
	owned := map[string][]string{}
	sides := map[string]string{}
	for _, file := range []string{"class_order_grain30_test.go", "dedicated_test.go"} {
		tree, parseFileError := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		for _, decl := range tree.Decls {
			if group, ok := decl.(*ast.GenDecl); ok && group.Tok == token.CONST {
				for _, spec := range group.Specs {
					value, isValueSpec := spec.(*ast.ValueSpec)
					if !isValueSpec {
						test.Fatalf("%s: a const declaration holds a %T", file, spec)
					}
					for index, name := range value.Names {
						if index < len(value.Values) {
							if literal, ok := value.Values[index].(*ast.BasicLit); ok && literal.Kind == token.STRING {
								unquoted, unquoteError := strconv.Unquote(literal.Value)
								if unquoteError != nil {
									test.Fatalf("%s: const %s: %v", file, name.Name, unquoteError)
								}
								constants[name.Name] = unquoted
							}
						}
					}
				}
			}
			function, ok := decl.(*ast.FuncDecl)
			if !ok || !strings.HasPrefix(function.Name.Name, "TestPortMatchesGoCohere") {
				continue
			}
			if strings.HasPrefix(function.Name.Name, "TestPortMatchesGoCohereClassOrder_") {
				statement, _ := function.Body.List[len(function.Body.List)-1].(*ast.ExprStmt)
				var call *ast.CallExpr
				if statement != nil {
					call, _ = statement.X.(*ast.CallExpr)
				}
				if call == nil || len(call.Args) != 2 {
					test.Fatalf("%s: not a class-order side", function.Name.Name)
				}
				helper, _ := call.Fun.(*ast.Ident)
				side, _ := call.Args[1].(*ast.Ident)
				if helper == nil || helper.Name != "jsonPortClassOrderRun" || side == nil {
					test.Fatalf("%s: not a class-order side", function.Name.Name)
				}
				if owner, taken := sides[side.Name]; taken {
					test.Fatalf("%s and %s both run %s", owner, function.Name.Name, side.Name)
				}
				sides[side.Name] = function.Name.Name
			}
			if file != "dedicated_test.go" {
				continue
			}
			statement, _ := function.Body.List[len(function.Body.List)-1].(*ast.ExprStmt)
			if statement == nil {
				test.Fatalf("%s: not a dedicated owner", function.Name.Name)
			}
			call, _ := statement.X.(*ast.CallExpr)
			if call == nil || len(call.Args) != 3 {
				test.Fatalf("%s: not a dedicated owner", function.Name.Name)
			}
			helper, _ := call.Fun.(*ast.Ident)
			key, _ := call.Args[1].(*ast.Ident)
			part, _ := call.Args[2].(*ast.Ident)
			if helper == nil || helper.Name != "jsonPortDedicatedAgree" || key == nil || part == nil {
				test.Fatalf("%s: not a dedicated owner", function.Name.Name)
			}
			owned[key.Name] = append(owned[key.Name], part.Name)
		}
	}
	// Class order's tests are its sides between them, each run by one test: _000 the Go oracle against the stored
	// answer, and every other side against that answer.
	if !slices.Equal(slices.Sorted(maps.Keys(sides)), []string{
		"jsonClassOrderGo",
		"jsonClassOrderJavaScript",
		"jsonClassOrderNode",
		"jsonClassOrderRelease",
		"jsonClassOrderSanitized",
	}) || len(sides) != len(jsonClassOrderSides) {
		test.Fatalf("class-order sides run: %v, want each of the %d once", sides, len(jsonClassOrderSides))
	}
	keys := map[string]bool{}
	for name, parts := range owned {
		key, ok := constants[name]
		if !ok || slices.Contains(oracles.ClassOrderParts, key) || !slices.Contains(jsonPortDedicatedKeys, key) ||
			keys[key] {
			test.Fatalf("%s owned by %v is not a dedicated case of its own", name, parts)
		}
		keys[key] = true
		slices.Sort(parts)
		if !slices.Equal(parts, []string{"jsonPortWhole"}) &&
			!slices.Equal(parts, []string{"jsonPortJavaScript", "jsonPortSanitized", "jsonPortUnsanitized"}) {
			test.Fatalf("%s is owned by parts %v, want the whole once or each of the three parts once", key, parts)
		}
	}
	if len(keys) != len(jsonPortDedicatedKeys)-len(oracles.ClassOrderParts) {
		test.Fatalf(
			"%d of the %d dedicated cases besides class order's parts have owners",
			len(keys),
			len(jsonPortDedicatedKeys)-len(oracles.ClassOrderParts),
		)
	}
	test.Log("dedicated union intact; a planted disagreement in each dedicated case caught by exactly one owner")
}
