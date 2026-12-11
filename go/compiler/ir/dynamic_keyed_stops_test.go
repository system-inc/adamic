package ir

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// DynamicKeyedArrayPrototypeNames is the pinned Node's own list, less length, both ways: a name Node
// has and the table lacks would read undefined where Node hands out a method, and one the table has
// and Node lacks would stop where Node reads undefined. Node is the toolchain's, and a run without it
// fails rather than passing having compared nothing. Mutant: one name dropped from the table.
func TestDynamicKeyedArrayPrototypeNamesAreNodes(test *testing.T) {
	test.Parallel()
	node, pathError := toolchain.Path("node")
	if pathError != nil {
		test.Fatal(pathError)
	}
	output, outputError := toolchain.Command(
		node,
		"-e",
		"console.log(JSON.stringify(Object.getOwnPropertyNames(Array.prototype)))",
	).Output()
	if outputError != nil {
		test.Fatal(outputError)
	}
	var names []string
	if decodeError := json.Unmarshal(output, &names); decodeError != nil {
		test.Fatal(decodeError)
	}
	if !slices.Contains(names, "length") {
		test.Fatalf("Node's Array.prototype has no own length: %q", names)
	}
	table := DynamicKeyedArrayPrototypeNames.Names()
	for _, name := range names {
		if name != "length" && !slices.Contains(table, name) {
			test.Errorf("Node's Array.prototype has %q, which DynamicKeyedArrayPrototypeNames lacks", name)
		}
	}
	for index, name := range table {
		if name == "length" || !slices.Contains(names, name) {
			test.Errorf(
				"DynamicKeyedArrayPrototypeNames has %q, which isn't one of Node's Array.prototype names an array inherits",
				name,
			)
		}
		if slices.Contains(table[:index], name) {
			test.Errorf("DynamicKeyedArrayPrototypeNames has %q twice", name)
		}
	}
}

// Each of DynamicKeyedArrayPrototypeNames' lengths is the pinned Node's Array.prototype[name].length,
// both ways: natively a run-time key read hands out a closure carrying the table's length
// (dynamic_keyed_names.h, union.c), where the JavaScript backend hands out Node's own function, so a
// length the table has wrong reads wrong natively alone. Node is the toolchain's, and a run without
// it fails. Mutant: one length changed in the table.
func TestDynamicKeyedArrayPrototypeLengthsAreNodes(test *testing.T) {
	test.Parallel()
	node, pathError := toolchain.Path("node")
	if pathError != nil {
		test.Fatal(pathError)
	}
	output, outputError := toolchain.Command(
		node,
		"-e",
		"console.log(JSON.stringify(Object.fromEntries(Object.getOwnPropertyNames(Array.prototype).filter((name) => name !== 'length').map((name) => [name, Array.prototype[name].length]))))",
	).Output()
	if outputError != nil {
		test.Fatal(outputError)
	}
	var lengths map[string]int
	if decodeError := json.Unmarshal(output, &lengths); decodeError != nil {
		test.Fatal(decodeError)
	}
	if len(lengths) == 0 {
		test.Fatal("Node's Array.prototype has no functions")
	}
	table := map[string]int{}
	for _, function := range DynamicKeyedArrayPrototypeNames {
		table[function.Name] = function.Length
	}
	for name, length := range lengths {
		if held, found := table[name]; !found || held != length {
			test.Errorf(
				"Node's Array.prototype.%s has length %d, which DynamicKeyedArrayPrototypeNames doesn't hold for it",
				name,
				length,
			)
		}
	}
	for name, length := range table {
		if held, found := lengths[name]; !found || held != length {
			test.Errorf("DynamicKeyedArrayPrototypeNames holds %s with length %d, which isn't Node's", name, length)
		}
	}
}

// DynamicKeyedRegExpStringIteratorNames is the pinned Node's own list both ways: the string names of
// a matchAll iterator's prototype and of Iterator.prototype above it, in that order. A name Node has
// and the table lacks would read undefined where Node hands out a function, and one the table has and
// Node lacks would hand out a function where Node reads undefined. The table is whole only while the
// iterator has no own property and Object.prototype is next above, so both are held too. Node is the
// toolchain's, and a run without it fails. Mutant: one name dropped from the table.
func TestDynamicKeyedRegExpStringIteratorNamesAreNodes(test *testing.T) {
	test.Parallel()
	node, pathError := toolchain.Path("node")
	if pathError != nil {
		test.Fatal(pathError)
	}
	output, outputError := toolchain.Command(
		node,
		"-e",
		"const iterator = ''.matchAll(/(?:)/g); const prototype = Object.getPrototypeOf(iterator); const above = Object.getPrototypeOf(prototype); console.log(JSON.stringify({own: Object.getOwnPropertyNames(iterator), names: [...Object.getOwnPropertyNames(prototype), ...Object.getOwnPropertyNames(above)], objectAbove: Object.getPrototypeOf(above) === Object.prototype}))",
	).Output()
	if outputError != nil {
		test.Fatal(outputError)
	}
	var chain struct {
		Own         []string `json:"own"`
		Names       []string `json:"names"`
		ObjectAbove bool     `json:"objectAbove"`
	}
	if decodeError := json.Unmarshal(output, &chain); decodeError != nil {
		test.Fatal(decodeError)
	}
	if len(chain.Own) != 0 || !chain.ObjectAbove {
		test.Fatalf(
			"Node's matchAll iterator has own names %q, or Object.prototype isn't above Iterator.prototype (%v)",
			chain.Own,
			chain.ObjectAbove,
		)
	}
	table := DynamicKeyedRegExpStringIteratorNames.Names()
	if !slices.Equal(chain.Names, table) {
		test.Errorf(
			"Node's matchAll iterator inherits %q, where DynamicKeyedRegExpStringIteratorNames holds %q",
			chain.Names,
			table,
		)
	}
}

// Each of DynamicKeyedRegExpStringIteratorNames' lengths is the pinned Node's, read off a matchAll
// iterator, so constructor's is Iterator's, through its getter: natively the closure carries the
// table's length, where the JavaScript backend hands out Node's own function, so a length the table
// has wrong reads wrong natively alone. Node is the toolchain's, and a run without it fails. Mutant:
// one length changed in the table.
func TestDynamicKeyedRegExpStringIteratorLengthsAreNodes(test *testing.T) {
	test.Parallel()
	node, pathError := toolchain.Path("node")
	if pathError != nil {
		test.Fatal(pathError)
	}
	output, outputError := toolchain.Command(
		node,
		"-e",
		"const iterator = ''.matchAll(/(?:)/g); const prototype = Object.getPrototypeOf(iterator); const names = [...Object.getOwnPropertyNames(prototype), ...Object.getOwnPropertyNames(Object.getPrototypeOf(prototype))]; console.log(JSON.stringify(Object.fromEntries(names.map((name) => [name, iterator[name].length]))))",
	).Output()
	if outputError != nil {
		test.Fatal(outputError)
	}
	var lengths map[string]int
	if decodeError := json.Unmarshal(output, &lengths); decodeError != nil {
		test.Fatal(decodeError)
	}
	if len(lengths) == 0 {
		test.Fatal("Node's matchAll iterator inherits no functions")
	}
	table := map[string]int{}
	for _, function := range DynamicKeyedRegExpStringIteratorNames {
		table[function.Name] = function.Length
	}
	for name, length := range lengths {
		if held, found := table[name]; !found || held != length {
			test.Errorf(
				"Node's matchAll iterator's %s has length %d, which DynamicKeyedRegExpStringIteratorNames doesn't hold for it",
				name,
				length,
			)
		}
	}
	for name, length := range table {
		if held, found := lengths[name]; !found || held != length {
			test.Errorf(
				"DynamicKeyedRegExpStringIteratorNames holds %s with length %d, which isn't Node's",
				name,
				length,
			)
		}
	}
}

// dynamicKeyedFunctionNodeNames reads, on the pinned Node, the name of each function a run-time key
// read hands out, by its key off a receiver of its family, in each table's order: an object's, an
// array's, a matchAll iterator's and a Stats'. The keys come from the tables, written into the script
// as JSON, so a key the tables add is read too.
const dynamicKeyedFunctionNodeNames = "const receivers = {object: {}, array: [], iterator: ''.matchAll(/(?:)/g), stats: require('node:fs').statSync('.')}; console.log(JSON.stringify(Object.fromEntries(Object.entries(tables).map(([family, keys]) => [family, keys.map((key) => typeof receivers[family][key] === 'function' ? receivers[family][key].name : null)]))))"

// Each function a run-time key read hands out answers its name by a run-time key as the pinned Node's
// does (#xdcec18), and this holds the names native answers to Node's, every table entry: natively an
// immortal string the table writes (dynamic_keyed_names.h, union.c), where the JavaScript backend
// reads Node's own function's name, so a name the table has wrong reads wrong natively alone. A name
// is its key, but each family's constructor's, which is its constructor's own (Object, Array,
// Iterator, Stats), and a Stats' eight other functions', which are anonymous on Node and named the
// empty string. Node is the toolchain's, and a run without it fails. Mutant: one of
// DynamicKeyedStatsNodeNames' empty names written as its key.
func TestDynamicKeyedFunctionNodeNamesAreNodes(test *testing.T) {
	test.Parallel()
	node, pathError := toolchain.Path("node")
	if pathError != nil {
		test.Fatal(pathError)
	}
	tables := map[string][]string{
		"object":   append([]string{"constructor"}, DynamicKeyedPrototypeMethods...),
		"array":    DynamicKeyedArrayPrototypeNames.Names(),
		"iterator": DynamicKeyedRegExpStringIteratorNames.Names(),
		"stats":    DynamicKeyedStatsNames.Names(),
	}
	held := map[string][]string{
		"object":   DynamicKeyedObjectNodeNames,
		"array":    DynamicKeyedArrayPrototypeNodeNames,
		"iterator": DynamicKeyedRegExpStringIteratorNodeNames,
		"stats":    DynamicKeyedStatsNodeNames,
	}
	keys, encodeError := json.Marshal(tables)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	output, outputError := toolchain.Command(
		node,
		"-e",
		"const tables = "+string(keys)+"; "+dynamicKeyedFunctionNodeNames,
	).Output()
	if outputError != nil {
		test.Fatal(outputError)
	}
	var names map[string][]*string
	if decodeError := json.Unmarshal(output, &names); decodeError != nil {
		test.Fatal(decodeError)
	}
	for family, keys := range tables {
		if len(names[family]) != len(keys) || len(held[family]) != len(keys) {
			test.Errorf(
				"the %s family has %d keys, Node read %d names and the table holds %d",
				family,
				len(keys),
				len(names[family]),
				len(held[family]),
			)
			continue
		}
		for index, key := range keys {
			name := names[family][index]
			if name == nil {
				test.Errorf("Node's %s family hands out no function under %q", family, key)
				continue
			}
			if *name != held[family][index] {
				test.Errorf(
					"Node names the %s family's %s %q, where native answers %q",
					family,
					key,
					*name,
					held[family][index],
				)
			}
		}
	}
}

// dynamicKeyedStatsChain is how the pinned Node's fs.Stats is laid out: its own names, and of its
// prototype, Stats.prototype, the accessors and then the functions, StatsBase.prototype's functions
// after them less its constructor, which Stats.prototype's shadows, and any name on either prototype
// that is neither. Two premises make the tables whole: the prototype is fs.Stats.prototype (read
// without calling the deprecated fs.Stats), and Object.prototype is next above StatsBase.prototype.
const dynamicKeyedStatsChain = "const fs = require('node:fs'); const stats = fs.statSync('.'); const prototype = Object.getPrototypeOf(stats); const base = Object.getPrototypeOf(prototype); const describe = (object, name) => Object.getOwnPropertyDescriptor(object, name); const functions = (object) => Object.getOwnPropertyNames(object).filter((name) => typeof describe(object, name).value === 'function'); const neither = (object) => Object.getOwnPropertyNames(object).filter((name) => typeof describe(object, name).value !== 'function' && describe(object, name).get === undefined); console.log(JSON.stringify({own: Object.getOwnPropertyNames(stats), accessors: Object.getOwnPropertyNames(prototype).filter((name) => describe(prototype, name).get !== undefined), functions: [...functions(prototype), ...functions(base).filter((name) => name !== 'constructor')], neither: [...neither(prototype), ...neither(base)], shadowed: functions(prototype).includes('constructor') && functions(base).includes('constructor'), statsPrototype: prototype === fs.Stats.prototype, objectAbove: Object.getPrototypeOf(base) === Object.prototype, lengths: Object.fromEntries([...functions(prototype), ...functions(base).filter((name) => name !== 'constructor')].map((name) => [name, stats[name].length]))}))"

type dynamicKeyedStatsLayout struct {
	Own            []string       `json:"own"`
	Accessors      []string       `json:"accessors"`
	Functions      []string       `json:"functions"`
	Neither        []string       `json:"neither"`
	Shadowed       bool           `json:"shadowed"`
	StatsPrototype bool           `json:"statsPrototype"`
	ObjectAbove    bool           `json:"objectAbove"`
	Lengths        map[string]int `json:"lengths"`
}

// dynamicKeyedStatsLayoutOfNode runs dynamicKeyedStatsChain on the toolchain's Node, and fails the
// test unless its premises hold. A run without Node fails rather than passing having compared nothing.
func dynamicKeyedStatsLayoutOfNode(test *testing.T) dynamicKeyedStatsLayout {
	test.Helper()
	node, pathError := toolchain.Path("node")
	if pathError != nil {
		test.Fatal(pathError)
	}
	output, outputError := toolchain.Command(node, "-e", dynamicKeyedStatsChain).Output()
	if outputError != nil {
		test.Fatal(outputError)
	}
	var layout dynamicKeyedStatsLayout
	if decodeError := json.Unmarshal(output, &layout); decodeError != nil {
		test.Fatal(decodeError)
	}
	if !layout.StatsPrototype ||
		!layout.ObjectAbove ||
		!layout.Shadowed ||
		len(layout.Neither) != 0 ||
		len(layout.Functions) == 0 {
		test.Fatalf("Node's Stats isn't laid out as the tables hold it: %+v", layout)
	}
	return layout
}

// DynamicKeyedStatsNames is the pinned Node's own list both ways: the functions of a Stats'
// prototype and then of StatsBase.prototype above it, in that order. A name Node has and the table
// lacks would read undefined where Node hands out a function, and one the table has and Node lacks
// would hand out a function where Node reads undefined. Mutant: one name dropped from the table.
func TestDynamicKeyedStatsNamesAreNodes(test *testing.T) {
	test.Parallel()
	layout := dynamicKeyedStatsLayoutOfNode(test)
	if table := DynamicKeyedStatsNames.Names(); !slices.Equal(layout.Functions, table) {
		test.Errorf(
			"Node's Stats inherits the functions %q, where DynamicKeyedStatsNames holds %q",
			layout.Functions,
			table,
		)
	}
}

// Each of DynamicKeyedStatsNames' lengths is the pinned Node's, read off a Stats, so constructor's is
// Stats' own: natively the closure carries the table's length, where the JavaScript backend hands out
// Node's own function, so a length the table has wrong reads wrong natively alone. Mutant: one length
// changed in the table.
func TestDynamicKeyedStatsLengthsAreNodes(test *testing.T) {
	test.Parallel()
	layout := dynamicKeyedStatsLayoutOfNode(test)
	table := map[string]int{}
	for _, function := range DynamicKeyedStatsNames {
		table[function.Name] = function.Length
	}
	for name, length := range layout.Lengths {
		if held, found := table[name]; !found || held != length {
			test.Errorf(
				"Node's Stats' %s has length %d, which DynamicKeyedStatsNames doesn't hold for it",
				name,
				length,
			)
		}
	}
	for name, length := range table {
		if held, found := layout.Lengths[name]; !found || held != length {
			test.Errorf("DynamicKeyedStatsNames holds %s with length %d, which isn't Node's", name, length)
		}
	}
}

// statsHeldNames are the fields node_fs_file.c's stat shape holds, its stat_fields, in its order:
// Node's fourteen own numbers and then Stats.prototype's four Dates (#6xfkdwj). A run-time key read
// answers these from the shape.
var statsHeldNames = []string{
	"dev",
	"mode",
	"nlink",
	"uid",
	"gid",
	"rdev",
	"blksize",
	"ino",
	"size",
	"blocks",
	"atimeMs",
	"mtimeMs",
	"ctimeMs",
	"birthtimeMs",
	"atime",
	"mtime",
	"ctime",
	"birthtime",
}

// statsHeldNames is exactly the pinned Node's Stats fields, its own names and then Stats.prototype's
// date accessors, in order, so native holds every field Node gives and a later enumeration needn't
// reorder. Each of DynamicKeyedStatsFieldNames, the fields wasm32-wasi stops on, is one of them, in
// Node's order, and StatsFieldOperations names an operation for each and for nothing else. Mutants:
// one name dropped from statsHeldNames; one wasm32 name not one of Node's.
func TestDynamicKeyedStatsFieldNamesAreNodes(test *testing.T) {
	test.Parallel()
	layout := dynamicKeyedStatsLayoutOfNode(test)
	fields := append(slices.Clone(layout.Own), layout.Accessors...)
	if !slices.Equal(fields, statsHeldNames) {
		test.Errorf("Node's Stats has the fields %q, where native's stat shape holds %q", fields, statsHeldNames)
	}
	held := slices.DeleteFunc(
		slices.Clone(fields),
		func(name string) bool { return !slices.Contains(DynamicKeyedStatsFieldNames, name) },
	)
	if !slices.Equal(held, DynamicKeyedStatsFieldNames) {
		test.Errorf(
			"DynamicKeyedStatsFieldNames holds %q, which in Node's order and among Node's fields is %q",
			DynamicKeyedStatsFieldNames,
			held,
		)
	}
	if len(StatsFieldOperations) != len(DynamicKeyedStatsFieldNames) {
		test.Errorf(
			"StatsFieldOperations names %d operations for %d fields",
			len(StatsFieldOperations),
			len(DynamicKeyedStatsFieldNames),
		)
	}
	for _, name := range DynamicKeyedStatsFieldNames {
		if _, found := StatsFieldOperations[name]; !found {
			test.Errorf("StatsFieldOperations names no operation for %s", name)
		}
	}
}

// A run-time key read of a Stats is closed against the pinned Node's Stats both ways (Adamic's
// conditions on #zhrjf2t): every own key of a real fs.statSync result, every accessor and every
// function of Stats.prototype and StatsBase.prototype is in exactly one of native's held fields
// (statsHeldNames) and DynamicKeyedStatsNames, so no name of Node's reaches the undefined a run-time
// key read gives any other key, and no name in the two is one Node lacks. Object.prototype's names,
// above StatsBase.prototype, answer as on any object. Mutant: ino dropped from statsHeldNames, so
// Node's ino would read undefined natively.
func TestDynamicKeyedStatsChainIsClosed(test *testing.T) {
	test.Parallel()
	layout := dynamicKeyedStatsLayoutOfNode(test)
	chain := slices.Concat(layout.Own, layout.Accessors, layout.Functions, layout.Neither)
	tables := map[string][]string{
		"statsHeldNames":         statsHeldNames,
		"DynamicKeyedStatsNames": DynamicKeyedStatsNames.Names(),
	}
	for _, name := range chain {
		holders := []string{}
		for table, names := range tables {
			if slices.Contains(names, name) {
				holders = append(holders, table)
			}
		}
		if len(holders) != 1 {
			test.Errorf(
				"Node's Stats has %s, which %d of the held fields and the functions hold (%q), not one",
				name,
				len(holders),
				holders,
			)
		}
	}
	for table, names := range tables {
		for _, name := range names {
			if !slices.Contains(chain, name) {
				test.Errorf("%s holds %s, which isn't one of Node's Stats names", table, name)
			}
		}
	}
}
