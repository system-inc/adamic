package unit_key

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"testing"
)

// lowerHexSha256 is the shape of a key: 64 lowercase hex characters.
var lowerHexSha256 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// unitPartsFixture is a full parts value, built fresh each call so a test may change its maps and slices.
func unitPartsFixture() Parts {
	return Parts{
		Kind:        "test",
		Package:     "example.test/m/a",
		Select:      Select{Run: "TestOne", Skip: "TestTwo"},
		Floor:       FloorExec,
		Closure:     "closure-hash",
		Reads:       "reads-hash",
		Folders:     "folders-hash",
		Tools:       map[string]string{"go": "go1.27", "node": "v24"},
		Environment: map[string]string{"ADAMIC_GATE_SAMPLE": "1", "ADAMIC_TEST_WASI": "1"},
		GateInputs:  "gate-hash",
		LaunchRuns:  []string{"alpha", "beta"},
	}
}

// keyOrFail is parts' key, failing the test when it can't be made.
func keyOrFail(test *testing.T, parts Parts) string {
	test.Helper()
	key, keyError := parts.Key()
	if keyError != nil {
		test.Fatal(keyError)
	}
	return key
}

func TestAKeyIsStableAndSixtyFourLowercaseHexCharacters(test *testing.T) {
	test.Parallel()
	first := keyOrFail(test, unitPartsFixture())
	second := keyOrFail(test, unitPartsFixture())
	if first != second {
		test.Errorf("the same parts keyed %s and then %s", first, second)
	}
	if !lowerHexSha256.MatchString(first) {
		test.Errorf("key %q isn't 64 lowercase hex characters", first)
	}
}

func TestAKeyHashesTheSchemeANewlineAndTheCanonicalText(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name      string
		parts     Parts
		canonical string
	}{
		{
			name: "every field set, maps and launch runs given out of order",
			parts: Parts{
				Kind:        "test",
				Package:     "example.test/m/a",
				Select:      Select{Run: "TestOne", Skip: "TestTwo"},
				Floor:       FloorExec,
				Closure:     "closure-hash",
				Reads:       "reads-hash",
				Folders:     "folders-hash",
				Tools:       map[string]string{"node": "v24", "go": "go1.27"},
				Environment: map[string]string{"ADAMIC_TEST_WASI": "1", "ADAMIC_GATE_SAMPLE": "1"},
				GateInputs:  "gate-hash",
				LaunchRuns:  []string{"beta", "alpha"},
			},
			canonical: `{"kind":"test","package":"example.test/m/a","select":{"run":"TestOne","skip":"TestTwo"},` +
				`"floor":"exec","closure":"closure-hash","reads":"reads-hash","folders":"folders-hash",` +
				`"tools":{"go":"go1.27","node":"v24"},` +
				`"environment":{"ADAMIC_GATE_SAMPLE":"1","ADAMIC_TEST_WASI":"1"},"gateInputs":"gate-hash",` +
				`"launchRuns":["alpha","beta"]}`,
		},
		{
			name: "the whole tree set, and characters HTML escaping would change",
			parts: Parts{
				Kind:        "test",
				Package:     "example.test/m/a<b>&c",
				Floor:       FloorNone,
				WholeTree:   "tree-object",
				Tools:       map[string]string{"go": "go1.27"},
				Environment: map[string]string{},
				LaunchRuns:  []string{"only"},
			},
			canonical: `{"kind":"test","package":"example.test/m/a<b>&c","select":{"run":"","skip":""},` +
				`"floor":"none","closure":"","reads":"","folders":"","wholeTree":"tree-object",` +
				`"tools":{"go":"go1.27"},"environment":{},"gateInputs":"","launchRuns":["only"]}`,
		},
		{
			name:  "the zero parts, with empty maps and an empty list in place of null",
			parts: Parts{},
			canonical: `{"kind":"","package":"","select":{"run":"","skip":""},"floor":"","closure":"","reads":"",` +
				`"folders":"","tools":{},"environment":{},"gateInputs":"","launchRuns":[]}`,
		},
	}
	for _, each := range cases {
		test.Run(each.name, func(test *testing.T) {
			test.Parallel()
			// The scheme is written out here, not read from Scheme, so a change to it is a change this test sees.
			sum := sha256.Sum256([]byte("adamic-unit-v7-guard-reads-apart\n" + each.canonical))
			want := hex.EncodeToString(sum[:])
			if got := keyOrFail(test, each.parts); got != want {
				test.Errorf("key %s, want %s, the sha256 of the scheme, a newline and %s", got, want, each.canonical)
			}
		})
	}
}

// The scheme ends in words for its change, since two branches that each raise a bare number write the same line, which
// git merges in silence along with the test that spells it out. Mutant: the scheme with its number alone.
func TestASchemeNamesItsChange(test *testing.T) {
	test.Parallel()
	if !regexp.MustCompile(`^adamic-unit-v[0-9]+(-[a-z]+){2,}$`).MatchString(Scheme) {
		test.Errorf("the scheme %q doesn't end in words for its change", Scheme)
	}
}

func TestAKeyOfNilToolsEnvironmentAndLaunchRunsIsTheKeyOfEmptyOnes(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name      string
		makeNil   func(parts *Parts)
		makeEmpty func(parts *Parts)
	}{
		{
			name:      "tools",
			makeNil:   func(parts *Parts) { parts.Tools = nil },
			makeEmpty: func(parts *Parts) { parts.Tools = map[string]string{} },
		},
		{
			name:      "environment",
			makeNil:   func(parts *Parts) { parts.Environment = nil },
			makeEmpty: func(parts *Parts) { parts.Environment = map[string]string{} },
		},
		{
			name:      "launch runs",
			makeNil:   func(parts *Parts) { parts.LaunchRuns = nil },
			makeEmpty: func(parts *Parts) { parts.LaunchRuns = []string{} },
		},
	}
	for _, each := range cases {
		test.Run(each.name, func(test *testing.T) {
			test.Parallel()
			withNil := unitPartsFixture()
			each.makeNil(&withNil)
			withEmpty := unitPartsFixture()
			each.makeEmpty(&withEmpty)
			if nilKey, emptyKey := keyOrFail(test, withNil), keyOrFail(test, withEmpty); nilKey != emptyKey {
				test.Errorf("nil %s keyed %s and an empty one keyed %s", each.name, nilKey, emptyKey)
			}
		})
	}
}

func TestAKeyDoesNotDependOnTheOrderOfLaunchRuns(test *testing.T) {
	test.Parallel()
	first := unitPartsFixture()
	first.LaunchRuns = []string{"alpha", "beta", "gamma"}
	second := unitPartsFixture()
	second.LaunchRuns = []string{"gamma", "alpha", "beta"}
	if firstKey, secondKey := keyOrFail(test, first), keyOrFail(test, second); firstKey != secondKey {
		test.Errorf("launch runs in two orders keyed %s and %s", firstKey, secondKey)
	}
}

func TestAKeyLeavesTheCallersLaunchRunsInTheirOrder(test *testing.T) {
	test.Parallel()
	parts := unitPartsFixture()
	parts.LaunchRuns = []string{"gamma", "alpha", "beta"}
	keyOrFail(test, parts)
	if want := []string{"gamma", "alpha", "beta"}; !slices.Equal(parts.LaunchRuns, want) {
		test.Errorf("launch runs %v after keying, want %v as the caller gave them", parts.LaunchRuns, want)
	}
}

func TestAKeyMovesWithEachFieldOfTheParts(test *testing.T) {
	test.Parallel()
	changes := []struct {
		name   string
		change func(parts *Parts)
	}{
		{"the kind", func(parts *Parts) { parts.Kind = "build" }},
		{"the package", func(parts *Parts) { parts.Package = "example.test/m/b" }},
		{"the select run", func(parts *Parts) { parts.Select.Run = "TestThree" }},
		{"the select skip", func(parts *Parts) { parts.Select.Skip = "TestFour" }},
		{"the floor", func(parts *Parts) { parts.Floor = FloorNone }},
		{"the closure", func(parts *Parts) { parts.Closure = "closure-other" }},
		{"the reads", func(parts *Parts) { parts.Reads = "reads-other" }},
		{"the folders", func(parts *Parts) { parts.Folders = "folders-other" }},
		{"the whole tree", func(parts *Parts) { parts.WholeTree = "tree-object" }},
		{"one tool's value", func(parts *Parts) { parts.Tools["go"] = "go1.28" }},
		{"a tool added", func(parts *Parts) { parts.Tools["wasmtime"] = "38.0.3" }},
		{"a tool removed", func(parts *Parts) { delete(parts.Tools, "node") }},
		{"one switch's value", func(parts *Parts) { parts.Environment["ADAMIC_GATE_SAMPLE"] = "2" }},
		{"a switch added", func(parts *Parts) { parts.Environment["ADAMIC_GATE_COHERE"] = "1" }},
		{"a switch removed", func(parts *Parts) { delete(parts.Environment, "ADAMIC_TEST_WASI") }},
		{"the gate inputs", func(parts *Parts) { parts.GateInputs = "gate-other" }},
		{"a launch run added", func(parts *Parts) { parts.LaunchRuns = append(parts.LaunchRuns, "gamma") }},
		{"a launch run changed", func(parts *Parts) { parts.LaunchRuns[0] = "delta" }},
	}
	baseKey := keyOrFail(test, unitPartsFixture())
	movedBy := map[string]string{}
	for _, each := range changes {
		changed := unitPartsFixture()
		each.change(&changed)
		changedKey := keyOrFail(test, changed)
		if changedKey == baseKey {
			test.Errorf("changing %s left the key at %s", each.name, baseKey)
		}
		if earlier, seen := movedBy[changedKey]; seen {
			test.Errorf("changing %s and changing %s both keyed %s", each.name, earlier, changedKey)
		}
		movedBy[changedKey] = each.name
	}
}

func TestAKeyMovesWhenTheWholeTreeChanges(test *testing.T) {
	test.Parallel()
	first := unitPartsFixture()
	first.WholeTree = "tree-one"
	second := unitPartsFixture()
	second.WholeTree = "tree-two"
	if firstKey, secondKey := keyOrFail(test, first), keyOrFail(test, second); firstKey == secondKey {
		test.Errorf("two whole trees keyed the same, %s", firstKey)
	}
}

func TestAPairsHashOfNilAndEmptyAreEqual(test *testing.T) {
	test.Parallel()
	nilHash, nilError := pairsHash(nil)
	if nilError != nil {
		test.Fatal(nilError)
	}
	emptyHash, emptyError := pairsHash([][2]string{})
	if emptyError != nil {
		test.Fatal(emptyError)
	}
	if nilHash != emptyHash {
		test.Errorf("nil pairs hashed %s and empty pairs hashed %s", nilHash, emptyHash)
	}
	sum := sha256.Sum256([]byte("[]"))
	if want := hex.EncodeToString(sum[:]); nilHash != want {
		test.Errorf("no pairs hashed %s, want the sha256 of [], %s", nilHash, want)
	}
}

func TestAPairsHashIsTheSha256OfThePairsCanonicalJsonInOrder(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name      string
		pairs     [][2]string
		canonical string
	}{
		{"one pair", [][2]string{{"a", "1"}}, `[["a","1"]]`},
		{"two pairs in the order given", [][2]string{{"b", "2"}, {"a", "1"}}, `[["b","2"],["a","1"]]`},
		{"characters HTML escaping would change", [][2]string{{"a<b", "&"}}, `[["a<b","&"]]`},
	}
	for _, each := range cases {
		test.Run(each.name, func(test *testing.T) {
			test.Parallel()
			got, hashError := pairsHash(each.pairs)
			if hashError != nil {
				test.Fatal(hashError)
			}
			sum := sha256.Sum256([]byte(each.canonical))
			if want := hex.EncodeToString(sum[:]); got != want {
				test.Errorf("hash %s, want %s, the sha256 of %s", got, want, each.canonical)
			}
		})
	}
}

func TestAPairsHashMovesWithTheOrderTheNamesAndTheValues(test *testing.T) {
	test.Parallel()
	base := [][2]string{{"a", "1"}, {"b", "2"}}
	others := []struct {
		name  string
		pairs [][2]string
	}{
		{"the order", [][2]string{{"b", "2"}, {"a", "1"}}},
		{"a value", [][2]string{{"a", "1"}, {"b", "3"}}},
		{"a name", [][2]string{{"a", "1"}, {"c", "2"}}},
		{"a pair removed", [][2]string{{"a", "1"}}},
		{"the boundary between a name and its value", [][2]string{{"a1", ""}, {"b", "2"}}},
	}
	baseHash, baseError := pairsHash(base)
	if baseError != nil {
		test.Fatal(baseError)
	}
	for _, each := range others {
		otherHash, otherError := pairsHash(each.pairs)
		if otherError != nil {
			test.Fatal(otherError)
		}
		if otherHash == baseHash {
			test.Errorf("changing %s left the hash at %s", each.name, baseHash)
		}
	}
}
