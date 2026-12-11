package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

// Reflect.get(Object(value), key, value), 94's propertyOf, lowered as a read of an unknown by a key
// known only at run time (#zhgxzjg: Adamic's ruling on #axochk, the shape Compiler, Runtime and Emit
// accepted). The fixtures sit in reflect_get, since the flow and fresh corpora lower every program at
// the top of testdata. Each answer is held to Node natively, sanitized and released, and on the
// JavaScript backend; each stop is held to the same bytes on all three, since Node, running the
// source, has no stop. The receiver can't be pinned: Object(value) is value for an object, and a
// primitive, the one receiver that would differ, stops before the read.
func reflectGetFixture(test *testing.T, name string) string {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/reflect_get", name))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return path
}

// propertyOfAnswers is what property_of.a prints on Node.
const propertyOfAnswers = `code: "ENOENT"
errorCode: "ENOENT"
absent: undefined
message: ""
given message: "given"
name: "TypeError"
concatenated: "first"
substring: "second"
null: "Cannot read properties of null (reading 'code')"
undefined: "Cannot read properties of undefined (reading 'code')"
`

// arrayReadsAnswers is what array_reads.a prints on Node.
const arrayReadsAnswers = `numbers 0 number 1.5
numbers 1 number 2
numbers 3 undefined
numbers length number 3
booleans 0 boolean true
booleans 1 boolean false
booleans 2 undefined
booleans length number 2
strings 0 string a
strings 1 string b
strings 2 undefined
objects 0 object first
objects 1 object second
objects 2 undefined
maybe 0 number 4
maybe 1 undefined
maybe length number 2
mixed 0 number 5
mixed 1 string five
mixed 2 boolean true
mixed 3 null
empty 0 undefined
empty length number 0
missing undefined
leading zero undefined
negative undefined
fraction undefined
past the last index undefined
match 0 string bc
match 1 string c
match 2 undefined
match 3 undefined
match length number 3
match index number 1
match input string abcd
match groups undefined
nullable strings 0 string s
nullable strings 1 null
absent 0 object here
absent 1 undefined
either 0 null
either 1 undefined
either 2 object there
`

// arrayMethodsAnswers is what array_methods.a prints on Node.
const arrayMethodsAnswers = `constructor: function 1
at: function 1
concat: function 1
copyWithin: function 2
fill: function 1
find: function 1
findIndex: function 1
findLast: function 1
findLastIndex: function 1
lastIndexOf: function 1
pop: function 0
push: function 1
reverse: function 0
shift: function 0
unshift: function 1
slice: function 2
sort: function 1
splice: function 2
includes: function 1
indexOf: function 1
join: function 1
keys: function 0
entries: function 0
values: function 0
forEach: function 1
filter: function 1
flat: function 0
flatMap: function 1
map: function 1
every: function 1
some: function 1
reduce: function 1
reduceRight: function 1
toReversed: function 0
toSorted: function 1
toSpliced: function 2
with: function 2
toLocaleString: function 0
toString: function 0
valueOf: function 0
hasOwnProperty: function 1
isPrototypeOf: function 1
propertyIsEnumerable: function 1
__defineGetter__: function 2
__defineSetter__: function 2
__lookupGetter__: function 1
__lookupSetter__: function 1
map from two arrays: true
map read twice: true
map is filter: false
constructor is an object's: false
toString is an object's: false
toLocaleString is an object's: false
valueOf is an object's: true
hasOwnProperty is an object's: true
`

// tupleReadsAnswers is what tuple_reads.a prints on Node.
const tupleReadsAnswers = `literal 0 number 1.5
literal 1 string one
literal 2 undefined
literal length number 2
literal map is an array's: true
literal missing undefined
flags 0 boolean true
flags 1 number 2
flags 2 undefined
flags length number 2
flags map is an array's: true
flags missing undefined
nullable 0 null
nullable 1 string two
nullable 2 undefined
nullable length number 2
nullable map is an array's: true
nullable missing undefined
number entry 0 string b
number entry 1 number 2
number entry 2 undefined
number entry length number 2
number entry map is an array's: true
number entry missing undefined
string entry 0 string c
string entry 1 string see
string entry 2 undefined
string entry length number 2
string entry map is an array's: true
string entry missing undefined
boolean entry 0 string off
boolean entry 1 boolean false
boolean entry 2 undefined
boolean entry length number 2
boolean entry map is an array's: true
boolean entry missing undefined
indices 0 number 1
indices 1 number 2
indices 2 undefined
indices length number 2
indices map is an array's: true
indices missing undefined
`

// statsReadsAnswers is what stats_reads.a prints on Node.
const statsReadsAnswers = `size is the static read's: true
mtimeMs is the static read's: true
mtime: object, the static read's true, read twice true
atime: object, the static read's true, read twice true
mtime is atime: false
constructor: function 14
_checkModeProperty: function 1
isDirectory: function 0
isFile: function 0
isBlockDevice: function 0
isCharacterDevice: function 0
isSymbolicLink: function 0
isFIFO: function 0
isSocket: function 0
toString: function 0
valueOf: function 0
hasOwnProperty: function 1
_fsFileMode: undefined
missing: undefined
constructor from two Stats: true
constructor is an object's: false
isFile from two Stats: true
isFile is isDirectory: false
toString is an object's: true
still a directory: true
`

// functionLengthAnswers is what function_length.a prints on Node.
const functionLengthAnswers = `map: function number 1
push: function number 1
next: function number 0
isFile: function number 0
Stats constructor: function number 14
toString: function number 0
hasOwnProperty: function number 1
Object constructor: function number 1
arrow: function number 2
default: function number 1
rest: function number 1
declaration: function number 3
canonical: function number 2
canonical is the cache's: true
optional: function number 2
optional then default: function number 1
`

// functionNameAnswers is what function_name.a prints on Node: each name its key, but a constructor's,
// and a Stats' isFile's, which is anonymous on Node.
const functionNameAnswers = `map: function string [map]
array toString: function string [toString]
Array constructor: function string [Array]
object toString: function string [toString]
hasOwnProperty: function string [hasOwnProperty]
Object constructor: function string [Object]
next: function string [next]
iterator map: function string [map]
Iterator constructor: function string [Iterator]
isFile: function string []
Stats constructor: function string [Stats]
`

// functionLengthMethodsAnswers is what function_length_methods.a prints on Node.
const functionLengthMethodsAnswers = `literal method: function number 2
literal method still scales: 6
this parameter: function number 0
this parameter still called: 1
`

// matchAllReadsAnswers is what matchall_reads.a prints on Node.
const matchAllReadsAnswers = `next: function 0
constructor: function 0
reduce: function 1
toArray: function 0
forEach: function 1
some: function 1
every: function 1
find: function 1
map: function 1
filter: function 1
take: function 1
drop: function 1
flatMap: function 1
toString: function 0
toLocaleString: function 0
valueOf: function 0
hasOwnProperty: function 1
isPrototypeOf: function 1
propertyIsEnumerable: function 1
__defineGetter__: function 2
__defineSetter__: function 2
__lookupGetter__: function 1
__lookupSetter__: function 1
input: undefined
regex: undefined
done: undefined
lastIndex: undefined
missing: undefined
next from two iterators: true
next read twice: true
next is map: false
constructor from two iterators: true
constructor is an object's: false
map is an array's: false
toString is an object's: true
hasOwnProperty is an object's: true
next match: a1 at 0
match a2 at 3 digit 2
match a4 at 9 digit 4
done: true
`

// tupleCollectionsAnswers is what tuple_collections.a prints on Node.
const tupleCollectionsAnswers = `map spread 0 string on
map spread 1 boolean true
map spread 2 undefined
map spread length number 2
map spread map is an array's: true
map spread missing undefined
map entries 0 number 1
map entries 1 number 10
map entries 2 undefined
map entries length number 2
map entries map is an array's: true
map entries missing undefined
set entries 0 number 7
set entries 1 number 7
set entries 2 undefined
set entries length number 2
set entries map is an array's: true
set entries missing undefined
`

// undefinedSpreadAnswers is what undefined_spread.a prints on Node.
const undefinedSpreadAnswers = `keyed x undefined
keyed name undefined
static x undefined
tagged x undefined
tagged name string given
copied x number 3
copied name string p
spread count number 2
spread on boolean true
`

// prototypeNamesAnswers is what prototype_names.a prints on Node.
const prototypeNamesAnswers = `toString: function function
toLocaleString: function function
valueOf: function function
hasOwnProperty: function function
isPrototypeOf: function function
propertyIsEnumerable: function function
__defineGetter__: function function
__defineSetter__: function function
__lookupGetter__: function function
__lookupSetter__: function function
constructor: function function
true
true
true
`

// prototypeRuntimePlainAnswers is what prototype_runtime_plain.a prints on Node.
const prototypeRuntimePlainAnswers = `decoded object: function true
decoded number: function true
decoded boolean: function true
decode error: function true
read: function true
read error: function true
read bytes: function true
written: function true
write error: function true
listing: function true
listing error: function true
status: function true
status error: function true
map entry: function true
map number: function true
set boolean: function true
match: function true
`

// decodedScalarReadsAnswers is what decoded_scalar_reads.a prints on Node.
const decodedScalarReadsAnswers = `n number 1
b boolean true
s string text
count number 2
on boolean false
decoded result number 5
size number
symbolicLink boolean false
done boolean false
map value number 1
set value boolean true
present number 3
absent undefined
written number 4
cleared undefined
`

var reflectGetFamily95Answers = []struct{ file, stdout string }{
	{"delegating_getter.a", "0\n"},
	{"getter_reads_read_only_getter.a", "read only\n"},
	{"getter_throw_literal_error.a", "Error: literal\n"},
	{"getter_throw_read_type_error.a", "TypeError: read\n"},
	{"getter_throws_caught.a", "caught getter\n42\n"},
	{"ownership_arms.a", "42 42!\n"},
	{"setter_only.a", "undefined\n"},
	{"setter_only_override.a", "undefined\n"},
	{"setter_only_inherited.a", "undefined\n"},
	{"getter_delegate_field.a", "42\n"},
	{"getter_method_override.a", "42\n"},
	{"getter_key_loop.a", "field\ngetter\nundefined\n"},
	// A box made inside a getter's view read is no allocation the caller's passes need to see (Adamic's amendment on
	// #5np1c51): consumed in the getter's own body it's a temporary its emission frees, and returned it's the owned
	// result the descriptor helper transfers. Both run here and sanitized in TestReflectGetAnswersAgreeWithNode.
	{"getter_plain_union_field.ts", "true\n"},
	{"getter_returns_boxed_union.ts", "1\n"},
}

// Mutants, each its own run with the file restored by cmp: dynamic_slot's retain dropped (union.c), so
// read_twice.a's string is freed under its holder and ASan reads freed memory; keyed_getter skipped
// on an accessor, so getter.a's getter reads undefined; the Error message remap dropped, so
// property_of.a's empty message reads undefined; record.c's number and boolean shapes swapped, so
// records.a's booleans read as numbers; one closure dropped from union.c's prototype_methods, so
// prototype_names.a reads that name as undefined; a closure made for each read in place of the
// immortal one, so prototype_names.a's identities print false; json_decode.c's canonical shapes
// marked host, so prototype_decoded.a stops natively at its first constructor; map_set.c's iterator
// result shapes marked host, so prototype_runtime_plain.a stops natively at its map entry (a plain
// shape's flag is what answers now, #ey7aysy, not its registration); dynamic_slot's representation
// bytes read only for an object with a write order, as before #rany24c, so decoded_scalar_reads.a's
// decoded number panics natively; directory.c's byte for a status's size dropped, so that row
// panics; emptySpread's representation bytes dropped (reuse.go), so undefined_spread.a's absent
// fields panic natively (#2ncah99); keyed_array_element boxing a number array's elements as
// references, so array_reads.a's numbers are read as pointers natively; keyed_array's index bound
// taken as <= length, so array_reads.a's reads at length read past the last element natively
// (#ys4naww). #g187f1e's: one closure's length changed in dynamic_keyed_names.h, so
// array_methods.a's map has the wrong length natively; an array's toString handed Object.prototype's
// closure, so array_methods.a's toString is an object's natively; a closure made for each read in
// place of the immortal one, so array_methods.a's map read twice isn't itself natively; the
// helper's inherited-name answer dropped back to undefined, so array_methods.a's names read
// undefined on the JavaScript backend; keyed_tuple_slot boxing every slot by dynamic_slot, so
// tuple_reads.a's entries pairs panic natively, and boxing a runtime pair by its kinds before its
// bytes, so tuple_maybe_set.a's undefined reads as a number natively; the emitter's registration of
// a Map's pair shape dropped, so tuple_collections.a's map spread panics natively. #zhrjf2t's, a
// matchAll iterator's: one closure's length changed in dynamic_keyed_names.h, so matchall_reads.a's
// map has the wrong length natively; the iterator's input slot handed out, as before its stop, so
// matchall_reads.a's input is a string natively; a closure made for each read in place of the
// immortal one, so its next read twice isn't itself natively; the helper's iterator answer dropped,
// and its RuntimeValue stop put back natively, so matchall_reads.a stops at next on each. #zhrjf2t's,
// a Stats': one closure's length changed in dynamic_keyed_names.h, so stats_reads.a's isFile has the
// wrong length natively; _fsFileMode answered from its slot, so stats_reads.a's reads a number
// natively; size read through dynamic_slot rather than the shape's kind, so stats_reads.a panics
// natively; the helper's Stats test dropped, so stats_reads.a stops at size on the JavaScript backend.
// #6xfkdwj's, a Stats' every field: dev or ctime dropped from union.c's stats_held_names, so
// stop_host_stats_field.a's dev or stop_host_stats_ctime.a's ctime reads undefined natively.
// #xdcec18's, a function's length: union.c's closure arm stopping for length again, so
// function_length.a stops at map natively; the helper answering length on neither a program's
// AdamicClosure nor Node's own function, so function_length.a stops on the JavaScript backend; the
// lowering counting every parameter, so its default and rest rows read 2; the lowering counting a
// this parameter, so function_length_methods.a's this parameter row reads 1; and the emitter writing
// 0 on the closure the canonical cache hands back, so its canonical row reads 0 natively. #xdcec18's,
// a handed-out function's name: union.c's closure arm stopping for name again, so function_name.a
// stops at map natively; the helper's Node function stopping for name again, so it stops there on
// the JavaScript backend; Array's name written as constructor in dynamic_keyed_names.h, so its Array
// constructor row reads constructor natively.
func TestReflectGetAnswersAgreeWithNode(test *testing.T) {
	test.Parallel()
	for _, probe := range append([]struct{ file, stdout string }{
		{"property_of.a", propertyOfAnswers},
		{"read_twice.a", "namename\nname\n"},
		{"getter.a", "getter: \"ENOENT\"\nabsent: undefined\n"},
		{"records.a", "count: 3\nmissing: undefined\non: true\noff: false\nname: \"ada\"\nhere: 4\ngone: undefined\n"},
		{"literal_method.a", "described\nfunction\n"},
		{"prototype_object.a", "before\nfunction\n"},
		{"prototype_record.a", "value\nfunction\n"},
		{"prototype_names.a", prototypeNamesAnswers},
		{"prototype_decoded.a", "1 function function true\n3 function\nfunction\nfunction true\n"},
		{"prototype_runtime_plain.a", prototypeRuntimePlainAnswers},
		{"decoded_scalar_reads.a", decodedScalarReadsAnswers},
		{"undefined_spread.a", undefinedSpreadAnswers},
		{
			"spread_plain.a",
			"constructor function\ngiven x number constructor function\nwidth number constructor function\n",
		},
		{"array_reads.a", arrayReadsAnswers},
		{"stop_array.a", "before\nnumber\n"},
		{"array_methods.a", arrayMethodsAnswers},
		{"stop_array_method.a", "before\nfunction\n"},
		{"tuple_reads.a", tupleReadsAnswers},
		{"tuple_collections.a", tupleCollectionsAnswers},
		{
			"tuple_maybe_set.a",
			"pair 0 0 undefined\npair 0 1 undefined\npair 0 length number 2\npair 1 0 number 4\npair 1 1 number 4\npair 1 length number 2\n",
		},
		{"stop_tuple.a", "before\nnumber\n"},
		{"stop_tuple_indices.a", "before\nnumber\n"},
		{"matchall_reads.a", matchAllReadsAnswers},
		{"stop_host_matchall_input.a", "iterator\nundefined\n"},
		{"stop_host_matchall_next.a", "iterator\nfunction\n"},
		{"stats_reads.a", statsReadsAnswers},
		{"function_length.a", functionLengthAnswers},
		{"function_length_methods.a", functionLengthMethodsAnswers},
		{"function_name.a", functionNameAnswers},
		{"stop_function_length.a", "map function\nnumber\n"},
		{"stop_function_length_iterator.a", "next function\nnumber\n"},
		{"stop_host_object.a", "directory\nfunction\n"},
		{"stop_host_stats_method.a", "directory\nfunction\n"},
		{"stop_host_stats_size.a", "directory\nnumber\n"},
		{"stop_host_stats_field.a", "directory\nnumber\n"},
		{"stop_host_stats_ctime.a", "directory\nobject\n"},
		{
			"error_fields.a",
			"code: \"ENOENT\"\nmessage: \"ENOENT: no such file or directory, open '/nonexistent-adamic-reflect-get/file'\"\ncaught foo: undefined\ncaught in: code yes message yes foo no\nerrorCode: \"ENOENT\"\ncoded code: \"ERR_INVALID_ARG_VALUE\"\ncoded name: \"TypeError\"\ncoded foo: undefined\ncoded in: code yes message yes foo no\nthrown: \"thrown\"\nname: \"Error\"\nthrown foo: undefined\nthrown in: message yes name yes foo no\n",
		},
	}, reflectGetFamily95Answers...) {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path := reflectGetFixture(test, probe.file)
			truth := onNode(test, path)
			if difference := disagreement(run{stdout: []byte(probe.stdout)}, truth); difference != "" {
				test.Fatalf(
					"source Node: %s: exit %d, stdout %q, stderr %q",
					difference,
					truth.exitCode,
					truth.stdout,
					truth.stderr,
				)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("propertyOf must lower: %v", loweredError)
			}
			native, binary := natively(test, program)
			for name, got := range map[string]run{
				"native":     native,
				"release":    released(test, program),
				"javascript": onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(truth, got); difference != "" {
					test.Errorf(
						"%s: %s: exit %d, stdout %q, stderr %q",
						name,
						difference,
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
			if report := leaks(test, program, binary); report != "" {
				test.Errorf("leaked: %s", report)
			}
		})
	}
}

// A run-time key reads regexp indices through match provenance, including the
// match handed out by a lazy iterator. Restoring the test of the own "input"
// name in dynamic_keyed.go makes regexp_match_metadata.ts fail on JavaScript
// with a TypeError. The exec match and the single-name controls stay green.
func TestReflectGetRegExpMatchBrand(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ file, stdout string }{
		{"regexp_match_metadata.ts", "metadata\n"},
		{"regexp_match_exec.a", "1\nabc\nobject\ntrue\n1\n2\n"},
		{"regexp_match_single_metadata.ts", "text\nundefined\nundefined\nmetadata\n"},
		{"regexp_match_producers.a", "1:2\nundefined\n0:1\n2:3\ntrue\n"},
	} {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path := reflectGetFixture(test, probe.file)
			truth := onNode(test, path)
			if difference := disagreement(run{stdout: []byte(probe.stdout)}, truth); difference != "" {
				test.Fatalf("source Node: %s: %s", difference, optionsBaseShown(truth))
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("propertyOf must lower: %v", loweredError)
			}
			native, binary := natively(test, program)
			for name, got := range map[string]run{"native": native, "javascript": onJavaScriptBackend(test, program)} {
				if difference := disagreement(truth, got); difference != "" {
					test.Errorf("%s: %s: %s", name, difference, optionsBaseShown(got))
				}
			}
			if report := leaks(test, program, binary); report != "" {
				test.Errorf("leaked: %s", report)
			}
		})
	}
}

// reflectGetStops are the stop fixtures: what each prints before it stops, which stop and key, and
// what Node prints running the source.
var reflectGetStops = []struct{ file, stdout, stop, key, node string }{
	{"stop_primitive.a", "before\n", "Primitive", "length", "before\nnumber\n"},
	{"stop_private.a", "hidden\n", "Private", "#x", "hidden\nundefined\n"},
	{"stop_method.a", "thing\n", "Method", "describe", "thing\nfunction\n"},
	{"stop_prototype_class.a", "thing\n", "ClassConstructor", "constructor", "thing\nfunction\n"},
	{"stop_proto.a", "before\n", "Proto", "__proto__", "before\nobject\n"},
	{"stop_host_iterator.a", "iterator\n", "RuntimeValue", "constructor", "iterator\nfunction\n"},
	{"stop_host_stats_date.a", "mtime object\n", "RuntimeValue", "getTime", "mtime object\nfunction\n"},
	{"stop_host_iterator_next.a", "iterator\n", "RuntimeValue", "next", "iterator\nfunction\n"},
	{"stop_host_set_iterator_next.a", "iterator\n", "RuntimeValue", "next", "iterator\nfunction\n"},
	{"stop_host_memory_field.a", "memory\n", "RuntimeValue", "rss", "memory\nnumber\n"},
	{"stop_host_memory_heap.a", "memory number\n", "RuntimeValue", "heapUsed", "memory number\nnumber\n"},
	{"stop_host_dirent.a", "entries true\n", "RuntimeValue", "isFile", "entries true\nfunction\n"},
	{"stop_host_performance_mark.a", "mark adamic\n", "RuntimeValue", "name", "mark adamic\nstring\n"},
	{"stop_host_handle.a", "handle true\n", "RuntimeValue", "setBlocking", "handle true\nfunction\n"},
	{"stop_host_watcher.a", "watching\n", "RuntimeValue", "close", "watching\nfunction\n"},
	{"stop_host_collator.a", "collator\n", "RuntimeValue", "compare", "collator\nfunction\n"},
	{"stop_host_timeout.a", "scheduled\n", "RuntimeValue", "refresh", "scheduled\nfunction\n"},
	{"stop_host_groups.a", "groups true\n", "RuntimeValue", "letter", "groups true\nstring\n"},
	{"stop_host_error_prototype.a", "error made\n", "RuntimeValue", "valueOf", "error made\nfunction\n"},
	{"stop_host_fs_error_prototype.a", "caught\n", "RuntimeValue", "hasOwnProperty", "caught\nfunction\n"},
	{"stop_in_host_internal.a", "stats\n", "RuntimeValue", "_fsFileMode", "stats\ninternal absent\nsize number\n"},
	{"stop_in_host_method.a", "stats\n", "RuntimeValue", "isFile", "stats\nisFile yes\n"},
	{"stop_in_host_iterator.a", "iterator\n", "RuntimeValue", "input", "iterator\ninput no\n"},
	{"stop_in_host_literal.a", "", "RuntimeValue", "isFile", "isFile yes\ndev yes\nmtime yes\ninput no\nnext yes\n"},
	{"stop_in_host_error_code.a", "code ENOENT\n", "RuntimeValue", "code", "code ENOENT\nstats code none\n"},
	{"stop_hasownproperty_host.a", "stats\n", "RuntimeValue", "_fsFileMode", "stats\ninternal false\n"},
	{
		"stop_string_host.a",
		"iterator\n",
		"RuntimeValue",
		"toString",
		"iterator\nstring [object RegExp String Iterator]\n",
	},
	{"stop_keys_host.a", "stats\n", "OwnKeys", "", "stats\nkeys true false\n"},
	{"stop_keys_iterator.a", "iterator\n", "OwnKeys", "", "iterator\nkeys []\n"},
	{"stop_keys_memory.a", "memory\n", "OwnKeys", "", "memory\nkeys rss,heapTotal,heapUsed,external,arrayBuffers\n"},
	{"stop_error_stack.a", "before\n", "ErrorProperty", "stack", "before\nstring\n"},
	{"stop_literal_getter.a", "got\n", "ObjectLiteralGetter", "value", "got\nstring\n"},
	{"stop_function_name.a", "double function 1\n", "Function", "name", "double function 1\nstring\n"},
}

// reflectGetStop is the run a stop fixture makes on each backend: what it printed, and the stop's
// words from go/compiler/ir's one table with the key it was reading.
func reflectGetStop(test *testing.T, stdout, stop, key string) run {
	test.Helper()
	// Object.keys of a host value stops in a whole message that names no key (ir.DynamicKeysStop).
	if stop == "OwnKeys" {
		return run{stdout: []byte(stdout), stderr: []byte("adamic: panic: " + ir.DynamicKeysStop + "\n"), exitCode: 70}
	}
	for _, entry := range ir.DynamicKeyedStops {
		if entry.Name == stop {
			return run{
				stdout:   []byte(stdout),
				stderr:   []byte("adamic: panic: " + entry.Message + " (reading '" + key + "')\n"),
				exitCode: 70,
			}
		}
	}
	test.Fatalf("no stop named %s", stop)
	return run{}
}

// Each stop, on both backends, in the same words byte for byte. The private stop's mutant is
// TestReflectGetPrivateMutantJavaScript's. stop_prototype_class.a's is the JavaScript helper finding a
// class's accessors through adamicFindAccessor, which takes Object's constructor for an accessor
// without a getter, so that backend stops in the setter-only stop's words.
// stop_host_iterator.a's is the JavaScript backend's AdamicIterator made a plain object again
// (library_map_set.go), so that backend hands out Object as a Map iterator's constructor.
// stop_host_stats_date.a reads a Stats' mtime, a host Date, by a key in turn. The other stop_host_
// rows are #ey7aysy's: a host object stops for every key. Their mutants are union.c's guard put back
// on Object.prototype's names only, so stop_host_dirent.a's isFile reads undefined natively, and
// TestReflectGetHostMutantJavaScript's. The rows from stop_host_dirent.a on, and
// stop_host_stats_date.a, pin each runtime shape marked host to Node (host_shapes_test.go's table
// names each one's fixture); a shape's host sentinel dropped, the groups shape's in
// go/internal/regexp/native.go or date_shape's in node_fs_file.c, and its fixture answers natively. The stop_in_host_
// rows are an in test on a host object (Adamic's ruling on
// #ey7aysy at 23:03Z). Their mutant is union.c's host_stop dropped from adamic_has_property, so
// stop_in_host_method.a's isFile answers no natively (stop_in_host_internal.a still stops, at the
// read the in test narrows, which keeps its own guard), and TestReflectGetInMutantJavaScript's.
// stop_hasownproperty_host.a and stop_string_host.a are the same ruling's other doors, hasOwnProperty
// (adamic_object_has) and ToPrimitive's own-toString test (adamic_object_own_function); their
// mutants are each guard dropped, so hasOwnProperty answers true and String answers [object Object]
// natively. The stop_keys_ rows are Object.keys of a host value, stopping in the keyless message
// (OwnKeys, Adamic's ruling at 08:28Z); their mutants are the keys guard dropped from
// adamic_object_keys and from adamic_class_object_keys, and the fixture each path serves answers from
// native's slots. stop_function_name.a reads a program's own function by a key in turn, its name,
// natively a closure and on the JavaScript backend an AdamicClosure, which stops in the Function form
// while its length answers (#xdcec18, function_length.a), and a handed-out function's name answers
// (function_name.a). Its mutant is union.c's closure arm answering the empty string for a program's
// closure's name, so the native leg runs on.
func TestReflectGetStopsAlikeOnBothBackends(test *testing.T) {
	test.Parallel()
	for _, probe := range reflectGetStops {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path := reflectGetFixture(test, probe.file)
			if truth := onNode(test, path); disagreement(run{stdout: []byte(probe.node)}, truth) != "" {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("the read must lower and stop at run time: %v", loweredError)
			}
			want := reflectGetStop(test, probe.stdout, probe.stop, probe.key)
			native, _ := natively(test, program)
			backend := onJavaScriptBackend(test, program)
			for name, got := range map[string]run{
				"native":     native,
				"release":    released(test, program),
				"javascript": backend,
			} {
				if difference := disagreement(want, got); difference != "" {
					test.Errorf(
						"%s: %s: exit %d, stdout %q, stderr %q",
						name,
						difference,
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
			if difference := disagreement(native, backend); difference != "" {
				test.Errorf("the backends differ: %s", difference)
			}
		})
	}
}

// The JavaScript backend's host test runs before an own property is read, as native's host_object
// does (#ey7aysy). Mutant: that early test dropped, so a host value is judged only after hasOwn, as
// before, and stop_host_dirent.a's isFile reads undefined there instead of stopping. A Stats answers
// before the host test (#zhrjf2t), so a Dirent is the pin.
func TestReflectGetHostMutantJavaScript(test *testing.T) {
	test.Parallel()
	path := reflectGetFixture(test, "stop_host_dirent.a")
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	code := javascript.JavaScript(program)
	const check = "\tif (host && !error) return adamicDynamicStop('RuntimeValue', key);\n"
	if strings.Count(code, check) != 1 {
		test.Fatal("the host check is not in the helper once")
	}
	mutated := filepath.Join(test.TempDir(), "program.mjs")
	if writeError := os.WriteFile(mutated, []byte(strings.Replace(code, check, "", 1)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	got := onNode(test, mutated)
	want := reflectGetStop(test, "entries true\n", "RuntimeValue", "isFile")
	if disagreement(want, got) == "" {
		test.Fatalf(
			"the host check's mutant survived: exit %d, stdout %q, stderr %q",
			got.exitCode,
			got.stdout,
			got.stderr,
		)
	}
}

// The JavaScript backend's in test stops on a host value as native's adamic_has_property does
// (#ey7aysy, Adamic's ruling at 23:03Z). Mutant: adamicDynamicHas answering key in value whatever
// the value, so stop_in_host_internal.a prints internal absent there and stops later, at the read of
// size its next in test narrows, which adamicDynamicRead guards.
func TestReflectGetInMutantJavaScript(test *testing.T) {
	test.Parallel()
	program, loweredError := lowered(test, reflectGetFixture(test, "stop_in_host_internal.a"))
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	code := javascript.JavaScript(program)
	const check = "const adamicDynamicHas = (value, key) => adamicHostValue(value) ? adamicHostStop(key) : key in value;\n"
	if strings.Count(code, check) != 1 {
		test.Fatal("the in test's host check is not in the runtime once")
	}
	mutated := filepath.Join(test.TempDir(), "program.mjs")
	if writeError := os.WriteFile(
		mutated,
		[]byte(strings.Replace(code, check, "const adamicDynamicHas = (value, key) => key in value;\n", 1)),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	got := onNode(test, mutated)
	if disagreement(reflectGetStop(test, "stats\n", "RuntimeValue", "_fsFileMode"), got) == "" {
		test.Fatalf(
			"the in test's mutant survived: exit %d, stdout %q, stderr %q",
			got.exitCode,
			got.stdout,
			got.stderr,
		)
	}
}

// The JavaScript backend keeps a class's private fields as string keys, so without its own stop a
// run-time key "#x" reads one there, where native stops. Mutant: the helper's private check dropped,
// and stop_private.a no longer stops on the JavaScript backend.
func TestReflectGetPrivateMutantJavaScript(test *testing.T) {
	test.Parallel()
	path := reflectGetFixture(test, "stop_private.a")
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	code := javascript.JavaScript(program)
	const check = "\tif (key.startsWith('#')) return adamicDynamicStop('Private', key);\n"
	if strings.Count(code, check) != 1 {
		test.Fatal("the private check is not in the helper once")
	}
	mutated := filepath.Join(test.TempDir(), "program.mjs")
	if writeError := os.WriteFile(mutated, []byte(strings.Replace(code, check, "", 1)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	got := onNode(test, mutated)
	want := reflectGetStop(test, "hidden\n", "Private", "#x")
	if disagreement(want, got) == "" {
		test.Fatalf(
			"the private check's mutant survived: exit %d, stdout %q, stderr %q",
			got.exitCode,
			got.stdout,
			got.stderr,
		)
	}
	test.Logf("private check dropped: JavaScript exit %d, stdout %q, stderr %q", got.exitCode, got.stdout, got.stderr)
}

// nullableArrayRefusal is unknownView's NotYet for an array with a nullable element held as a
// reference.
const nullableArrayRefusal = "an array with a nullable element viewed as unknown or object (null and undefined element tags)"

// Every other Reflect.get stays NotYet, as it was on main, and so does a whole program with one class
// getter the run-time read could call unseen, judged by its syntax: one that assigns, on a class the
// read never reaches; one that calls; one that reads another getter; one that writes an object field
// into a template, whose toString would run. Each is NotYet at the read, judged there before any
// getter's body is lowered. An
// Error subclass is NotYet at its class, so no emitted shape is an Error the read could miss
// (Runtime's must on #zhgxzjg): its stack, cause and errno reads never run on either backend, and
// when subclasses lower it goes red and asks for the mark. An object literal with a getter holding a
// method is NotYet at the method, so the read never meets that pair.
func TestReflectGetOtherShapesNotYet(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ file, at, what string }{
		{
			"notyet_two_arguments.a",
			"notyet_two_arguments.a:3:12",
			"Reflect.get other than Reflect.get(Object(value), key, value)",
		},
		{
			"notyet_distinct_instance.a",
			"notyet_distinct_instance.a:12:12",
			"Reflect.get other than Reflect.get(Object(value), key, value)",
		},
		{
			"notyet_readonly_delegating_getter.a",
			"notyet_readonly_delegating_getter.a:16:16",
			"a readonly view read by a run-time key in a program with a class getter",
		},
		{
			"notyet_receiver.a",
			"notyet_receiver.a:4:12",
			"Reflect.get other than Reflect.get(Object(value), key, value)",
		},
		{"notyet_unguarded.a", "notyet_unguarded.a:4:31", "Reflect.get of a value that may be null or undefined"},
		// A key that runs code could rebind the value between the target and the receiver, so the
		// getter would run on another instance than the read's (#m26ebzy: Node prints 42, main
		// printed 1 on both backends). Only an identifier or a string literal is admitted (Adamic's
		// ruling (a1) on #bbssdcy). The delegating twin was family 95's getter stop at the call; the
		// key's stop now answers first. Mutant: the key check dropped, and notyet_key_rebinds.a
		// lowers.
		{
			"notyet_key_rebinds.a",
			"notyet_key_rebinds.a:18:52",
			"Reflect.get by a key other than an identifier or a string literal",
		},
		{
			"notyet_key_rebinds_delegating.a",
			"notyet_key_rebinds_delegating.a:22:52",
			"Reflect.get by a key other than an identifier or a string literal",
		},
		{
			"notyet_getter_writes_field.a",
			"notyet_getter_writes_field.a:10:12",
			"a class getter that does more than return its fields and literals joined by operators",
		},
		{
			"notyet_getter_reads_writing_getter.a",
			"notyet_getter_reads_writing_getter.a:13:12",
			"a class getter that does more than return its fields and literals joined by operators",
		},
		{
			"notyet_getter_throw_concatenation.a",
			"notyet_getter_throw_concatenation.a:9:12",
			"a class getter that does more than return its fields and literals joined by operators",
		},
		{
			"notyet_getter_throw_stored_error.a",
			"notyet_getter_throw_stored_error.a:9:12",
			"a class getter that does more than return its fields and literals joined by operators",
		},
		{
			"notyet_getter_returns_allocated_message.a",
			"notyet_getter_returns_allocated_message.a:10:12",
			"a class getter that does more than return its fields and literals joined by operators",
		},
		{
			"notyet_getter_allocates.a",
			"notyet_getter_allocates.a:9:12",
			"a class getter that does more than return its fields and literals joined by operators",
		},
		{
			"notyet_getter_calls_writing_method.a",
			"notyet_getter_calls_writing_method.a:13:12",
			"a class getter that does more than return its fields and literals joined by operators",
		},
		{
			"notyet_getter_effect.a",
			"hostErrors.ts:16:12",
			"a class getter that does more than return its fields and literals joined by operators",
		},
		{
			"notyet_getter_call.a",
			"hostErrors.ts:16:12",
			"a class getter that does more than return its fields and literals joined by operators",
		},
		{
			"notyet_getter_on_getter.a",
			"hostErrors.ts:16:12",
			"a class getter that does more than return its fields and literals joined by operators",
		},
		{
			"notyet_getter_to_primitive.a",
			"hostErrors.ts:16:12",
			"a class getter that converts an object field to a primitive",
		},
		{
			"notyet_literal_getter_method.a",
			"notyet_literal_getter_method.a:10:5",
			"a non-accessor method in an accessor literal",
		},
		{"error_subclass.a", "error_subclass.a:5:17", "a computed class base; name the base class directly"},
		// An array whose elements may be null and are held as references holds null as a null
		// pointer, which the run-time key read can't tell from undefined (Language's must on
		// #ys4naww), so it's NotYet where an unknown views it, held directly (k07, k12, k02) or
		// reached through a field, a record's value or an element. Mutants: unknownView's
		// nullableReferenceArray test dropped, so each lowers and natively reads its null as undefined;
		// its index-signature step dropped, so the record row lowers.
		{"refuse_null_object_array.a", "refuse_null_object_array.a:10:24", nullableArrayRefusal},
		{"refuse_null_array_array.a", "refuse_null_array_array.a:6:24", nullableArrayRefusal},
		{"refuse_nulls.a", "refuse_nulls.a:6:24", nullableArrayRefusal},
		{"refuse_null_object_array_field.a", "refuse_null_object_array_field.a:10:35", nullableArrayRefusal},
		{"refuse_null_object_array_array.a", "refuse_null_object_array_array.a:10:35", nullableArrayRefusal},
		{"refuse_null_object_array_record.a", "refuse_null_object_array_record.a:10:35", nullableArrayRefusal},
		// A tuple an unknown reaches is read as an array (#g187f1e), so one whose length natively its
		// shape can't say is NotYet where it's viewed, and so is one whose null its slot holds as a null
		// pointer, as such an array is. tuple_reads.a's string | null slot is the control, boxed as a
		// Union, which answers null. Mutants: unknownView's variableTuple test dropped, so the optional
		// row lowers and natively reads [1]'s length as 2; nullableReferenceArray's tuple step dropped,
		// so the null row lowers and natively reads null as undefined.
		{
			"refuse_tuple_optional.a",
			"refuse_tuple_optional.a:11:42",
			"a tuple with optional or rest elements viewed as unknown or object (tuple length)",
		},
		{"refuse_tuple_null.a", "refuse_tuple_null.a:11:37", nullableArrayRefusal},
	} {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			_, loweredError := lowered(test, reflectGetFixture(test, probe.file))
			var notYet *lower.NotYet
			if !errors.As(loweredError, &notYet) ||
				!strings.Contains(loweredError.Error(), probe.at) ||
				!strings.Contains(loweredError.Error(), probe.what) {
				test.Fatalf("want NotYet at %s naming %q, got %v", probe.at, probe.what, loweredError)
			}
		})
	}
}

// hostErrors.ts as stage3 will carry it, 47's two helpers and propertyOf with Performance's message,
// lowered as the census lowers a root, lowers whole.
func TestPropertyOfHostErrorsLowers(test *testing.T) {
	test.Parallel()
	if _, loweredError := lowered(test, reflectGetFixture(test, "hostErrors.ts")); loweredError != nil {
		test.Fatalf("hostErrors.ts must lower with propertyOf: %v", loweredError)
	}
}

// Natively, a class's literal flag and method names come from the table the emitter writes for a
// program with the read (adamic_keyed_class). Mutant: the literal's row written false, so
// stop_literal_getter.a's getter is called and answers where both backends stop.
func TestReflectGetLiteralRowMutant(test *testing.T) {
	test.Parallel()
	program, loweredError := lowered(test, reflectGetFixture(test, "stop_literal_getter.a"))
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	code := native.C(program)
	row := regexp.MustCompile(`(\t\{&\w+, )true(, )`)
	if len(row.FindAllString(code, -1)) != 1 {
		test.Fatal("the table has no single literal row")
	}
	binary := filepath.Join(test.TempDir(), "mutant")
	if buildError := native.Build(
		row.ReplaceAllString(code, "${1}false${2}"),
		binary,
		native_runtime.Options{Sanitize: true},
	); buildError != nil {
		test.Fatal(buildError)
	}
	got := executeWith(test, []string{"ASAN_OPTIONS=detect_leaks=0"}, binary)
	if want := reflectGetStop(test, "got\n", "ObjectLiteralGetter", "value"); disagreement(want, got) == "" {
		test.Fatalf(
			"the literal row's mutant survived: exit %d, stdout %q, stderr %q",
			got.exitCode,
			got.stdout,
			got.stderr,
		)
	}
	test.Logf("literal row written false: native exit %d, stdout %q, stderr %q", got.exitCode, got.stdout, got.stderr)
}

// A program without a run-time key read emits no class table and no keyed read, so its C is what it
// was: the commit's proof compares this fixture's C with its base's byte for byte.
func TestReflectGetLeavesOtherProgramsAlone(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/arrow_this_super.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	if len(program.Classes) == 0 {
		test.Fatal("the fixture holds no class")
	}
	if code := native.C(
		program,
	); strings.Contains(code, "adamic_keyed_class") || strings.Contains(code, "adamic_dynamic_property_keyed") {
		test.Fatal("a program without the read carries its table")
	}
}

// Row 116 applies before the keyed runtime can see a half-masked descriptor.
func TestReflectGetRefusesMaskedGetter(test *testing.T) {
	test.Parallel()
	_, loweredError := lowered(test, reflectGetFixture(test, "refused_setter_masks_getter.a"))
	var refused *lower.Refused
	if !errors.As(loweredError, &refused) ||
		!strings.Contains(loweredError.Error(), "refused_setter_masks_getter.a:9:5") ||
		!strings.Contains(loweredError.Error(), "an accessor override that hides the inherited getter or setter") {
		test.Fatalf("expected the half-descriptor refusal at the class, got %v", loweredError)
	}
}

// The counted binary interface uses one retain for a borrowed data slot and transfers a getter's owned
// result. Counted builds also exercise the release path on a getter throw.
func TestReflectGetFamily95(test *testing.T) {
	test.Parallel()
	for _, probe := range reflectGetFamily95Answers {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path := reflectGetFixture(test, probe.file)
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			want := run{stdout: []byte(probe.stdout)}
			runner := filepath.Join(repository, "go", "tests", "oracle", "node", "node.mjs")
			generated := filepath.Join(test.TempDir(), "program.mjs")
			if writeError := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o600); writeError != nil {
				test.Fatal(writeError)
			}
			for name, source := range map[string]string{"Node": path, "JavaScript": generated} {
				got := execute(test, "node", "--disable-warning=ExperimentalWarning", runner, source)
				if difference := disagreement(want, got); difference != "" {
					test.Errorf("%s: %s", name, difference)
				}
			}
			binary := filepath.Join(test.TempDir(), "counted")
			if buildError := native.Build(
				native.C(program),
				binary,
				native_runtime.Options{Count: true},
			); buildError != nil {
				test.Fatal(buildError)
			}
			got := execute(test, binary)
			if string(got.stdout) != probe.stdout {
				test.Errorf("counted stdout %q, want %q", got.stdout, probe.stdout)
			}
			test.Logf("%s", got.stderr)
			if problem := leak_check.Unbalanced(
				leak_check.Run{Stdout: got.stdout, Stderr: got.stderr, ExitCode: got.exitCode},
			); problem != "" {
				test.Fatal(problem)
			}
		})
	}
}
