package oracle

import (
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// The checked dictionary view (lower's dictionaryView, #2v3xtgm, re-ruled Nov 23): a value typed object cast to
// MapLike<unknown> is tested at the cast, natively and on the JavaScript backend alike, for a record whose values are
// references or an array. These hold the checked view against Node.

// dictionaryViewPath is a fixture of records_dictionary_view, absolute.
func dictionaryViewPath(test *testing.T, name string) string {
	test.Helper()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/records_dictionary_view", name),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return path
}

// A record of references read through the view agrees with Node on both backends, with nothing leaked: tsc's
// moduleSpecifiers.ts shape over a record built by key of a string, an object, an array and undefined; a
// Record<string, string> whose raw string pointers read as a Union as they are; and a Record<string, string |
// undefined> whose undefined sits in a reference slot (Language's pin). Node's output is pinned so a fixture can't
// pass by printing nothing.
// M8 (#28ryata, cast_stop.mutants.md): remove the array bypass in native's narrow;
// array_cast.ts, array_identity.ts and array_walk.ts stop at the cast and go red.
func TestDictionaryViewAgreesWithNode(test *testing.T) {
	test.Parallel()
	for name, printed := range map[string]string{
		"array_cast.ts":      "before\nstring\nafter\n",
		"array_identity.ts":  "true\nfalse\ntruthy\n",
		"array_walk.ts":      "0=number\n1=number\nlength=number\npush=function\nmissing=undefined\ntrue\nfalse\n0,1\n0=string\n1=string\nindex=number\ninput=string\ngroups=object\nindices=object\nlength=number\npush=function\nmissing=undefined\ntrue\nfalse\n0,1,index,input,groups,indices\n",
		"walk_by_key.ts":     "import=string ./index.mjs\ntypes=object\nfiles=object\nmissing=undefined\ndone\n",
		"string_record.ts":   "main=./index.js\ntypes=./index.d.ts\ndone\n",
		"optional_record.ts": "a=string x\nb=undefined\ndone\n",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path := dictionaryViewPath(test, name)
			node := onNode(test, path)
			if node.exitCode != 0 || string(node.stdout) != printed {
				test.Fatalf("Node: %s", optionsBaseShown(node))
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("object seen as MapLike<unknown> in .ts must lower: %v", loweredError)
			}
			native, sanitized := natively(test, program)
			for backend, got := range map[string]run{
				"native":     native,
				"javascript": onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(node, got); difference != "" {
					test.Fatalf(
						"%s disagrees with Node (%s): Node %s; %s %s",
						backend,
						difference,
						optionsBaseShown(node),
						backend,
						optionsBaseShown(got),
					)
				}
			}
			if report := leaks(test, program, sanitized); report != "" {
				test.Fatal(report)
			}
		})
	}
}

// The cast and the computed prototype read can stop alike on both backends after the line before them.
// Node runs on to the end in each case. A fixed object and a class instance stop in the
// first words, a value not held as a record; a record of numbers and one of booleans in the second, a record whose
// values aren't references. Mutants: an unchecked narrow at the cast, and the literal and class rows hand the
// value on as Node does, or crash natively; the references test dropped, and the number and boolean rows read a
// scalar's bits as a pointer natively; the JavaScript mark always "reference", and the number and boolean rows read
// through on the JavaScript backend.
func TestDictionaryViewStops(test *testing.T) {
	test.Parallel()
	for name, stop := range map[string]struct{ node, stop string }{
		"array_proto.ts": {
			"before\nobject\nafter\n",
			"__proto__ isn't read by a run-time key yet (reading '__proto__')",
		},
		"fixed_literal.ts":  {"before\nstring\nafter\n", ir.DictionaryViewRecordStop},
		"class_instance.ts": {"before\nstring\nafter\n", ir.DictionaryViewRecordStop},
		"number_record.ts":  {"before\nnumber\nafter\n", ir.DictionaryViewReferencesStop},
		"boolean_record.ts": {"before\nboolean\nafter\n", ir.DictionaryViewReferencesStop},
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path := dictionaryViewPath(test, name)
			node := onNode(test, path)
			if node.exitCode != 0 || string(node.stdout) != stop.node {
				test.Fatalf("Node: %s", optionsBaseShown(node))
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("must lower: %v", loweredError)
			}
			native, _ := natively(test, program)
			want := run{stdout: []byte("before\n"), stderr: []byte("adamic: panic: " + stop.stop + "\n"), exitCode: 70}
			for backend, got := range map[string]run{
				"native":     native,
				"javascript": onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(want, got); difference != "" {
					test.Fatalf(
						"%s: %s: want %s; got %s",
						backend,
						difference,
						optionsBaseShown(want),
						optionsBaseShown(got),
					)
				}
			}
		})
	}
}
