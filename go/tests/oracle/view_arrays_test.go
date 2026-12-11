package oracle

import (
	"errors"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// recordSlotConstantStop is the slot read's own stop in record-slot-constant.ts, naming the read as it's written.
const recordSlotConstantStop = "adamic: panic: field read failed: options.rootDirs is not a string[]; expected string[], found another member of the index signature's union, which a computed-key or index-signature write may have stored\n"

// elementStop is a checked element read's stop, in the shape of every checked stop: what was read,
// is not a T; expected T, found K.
var elementStop = regexp.MustCompile(
	`^adamic: panic: element read failed: [^\n]+ is not a ([^;\n]+); expected ([^,\n]+), found ([^\n]+)\n$`,
)

// elementStopWords pins each road's exact words: the read's own text for an index or at read, and the
// receiver and road for a handout. Mutant: the expected clause dropped from the stop; every row goes red.
var elementStopWords = map[string]string{
	"index-lie":  "adamic: panic: element read failed: view._children[0] is not a Node; expected Node, found number\n",
	"at-lie":     "adamic: panic: element read failed: view._children.at(-1) is not a Node; expected Node, found number\n",
	"map-lie":    "adamic: panic: element read failed: view._children's element, in map is not a Node; expected Node, found number\n",
	"for-of-lie": "adamic: panic: element read failed: view._children's element, in for...of is not a Node; expected Node, found number\n",
	// A record's string[] member read out of its union slot (#y852c3c): a (string | number)[] alias stored
	// under lib through the index signature holds a 1, and the slot reach's read names itself. A pushed 1
	// can't be the lie: a push into any array of a program with a slot origin stops at compile time
	// (go/compiler/lower TestRecordSlotArrayWritesStop), so the alias holds it from the start, as per-read does.
	"record-slot-alias-lie": "adamic: panic: element read failed: opts.lib[1] is not a string; expected string, found number\n",
	// The same read of an undefined a (string | undefined)[] stored under lib holds: a `NULL` slot, as a
	// hole is natively, which the string contract fails closed on and never reads as a string. A real hole
	// can't be made there: an index write past the end, the only road to one, stops at compile time too.
	"record-slot-undefined-lie": "adamic: panic: element read failed: opts.lib[1] is not a string; expected string, found undefined\n",
}

// Ruling: Adamic.md#casts.view-element-read.
func TestViewArrays(test *testing.T) {
	test.Parallel()
	for _, name := range []string{
		"tagged-null-lie",
		"guard-forwarded",
		"guard-mutable-param",
		"guard-slice",
		"guard-spread",
		"guard-from",
		"legacy-null",
		"generic-object-lie",
		"identity",
		"cast-unknown",
		"cast-object",
		"cast-union",
		"storage-scalar",
		"storage-reference-lie",
		"storage-boolean-lie",
		"storage-maybe-lie",
		"renamed-lie",
		"find-result-lie",
		"findLast-result-lie",
		"join",
		"json",
		"string",
		"index-good",
		"index-lie",
		"try-lie",
		"optional-element",
		"unrelated-maybe",
		"at-lie",
		"per-read",
		"bounds",
		"object-wide",
		"generic",
		"no-element",
		"for-of-good",
		"for-of-lie",
		"values-lie",
		"forEach-good",
		"forEach-lie",
		"map-good",
		"map-lie",
		"filter-good",
		"filter-lie",
		"filter-predicate-good",
		"filter-predicate-lie",
		"narrowing-cast",
		"some-good",
		"some-lie",
		"every-good",
		"every-lie",
		"find-good",
		"find-lie",
		"findIndex-good",
		"findIndex-lie",
		"findLast-good",
		"findLast-lie",
		"findLastIndex-good",
		"findLastIndex-lie",
		"reduce-good",
		"reduce-lie",
		"mutable",
		"slice",
		"spread",
		"concat",
		"record-slot-alias-lie",
		"record-slot-undefined-lie",
		"record-slot-constant",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs("testdata/views_v3/" + name + ".ts")
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			node := onNode(test, path)
			if node.exitCode != 0 {
				test.Fatalf("source Node failed: %#v", node)
			}
			program, loweredError := lowered(test, path)
			// A narrowing cast of a viewed array is no road to an unchecked Identifier read. To a
			// mutable array it's the writable cast NotYet (cast-object and its twins), and to a
			// readonly one it's NotYet: views v3's per-read element check decides it at each read, so a write
			// through another alias is caught where it's read (Compiler's ruling on #53amvnn, Nov 23).
			if name == "narrowing-cast" {
				var notYet *lower.NotYet
				if !errors.As(loweredError, &notYet) ||
					notYet.What != "a checked view of the readonly array readonly Identifier[]'s elements "+
						"over readonly Node[]" {
					test.Fatalf("want the uncheckable cast refusal, got %v", loweredError)
				}
				return
			}
			if name == "guard-mutable-param" {
				var refused *lower.Refused
				if !errors.As(loweredError, &refused) ||
					!strings.Contains(refused.Error(), "adamic/invariant-mutable") {
					test.Fatalf("want existing mutable-storage invariant, got %v", loweredError)
				}
				return
			}
			if strings.HasPrefix(name, "guard-") ||
				name == "legacy-null" ||
				strings.HasPrefix(name, "cast-") ||
				name == "join" ||
				name == "json" ||
				name == "string" ||
				name == "mutable" ||
				name == "slice" ||
				name == "spread" ||
				name == "concat" {
				var notYet *lower.NotYet
				if !errors.As(loweredError, &notYet) {
					test.Fatalf("want NotYet at reader, got %v", loweredError)
				}
				if strings.HasPrefix(name, "cast-") &&
					notYet.What != "a cast that makes a viewed readonly array writable" {
					test.Fatal(notYet)
				}
				if name == "mutable" && !strings.Contains(notYet.What, "a checked view of mutable array field items") {
					test.Fatal(notYet)
				}
				return
			}
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			lying := strings.HasSuffix(name, "-lie") || name == "per-read" || name == "object-wide" || name == "generic"
			sanitized, binary := nativelyUncached(test, program)
			backends := map[string]run{
				"native":     releasedUncached(test, program),
				"sanitized":  sanitized,
				"javascript": onJavaScriptBackend(test, program),
			}
			// A failed check is a panic, never a throw: the program's own catch can't take it on any
			// backend, so each one exits 70 with the same words and none prints 'caught'.
			if name == "try-lie" {
				for backend, got := range backends {
					if got.exitCode != 70 ||
						strings.Contains(string(got.stdout), "caught") ||
						string(got.stderr) != string(backends["native"].stderr) {
						test.Fatalf(
							"%s: a failed element check inside a try with a catch: %#v; native stderr %q",
							backend,
							got,
							backends["native"].stderr,
						)
					}
				}
			}
			// Language's r06 on #y852c3c: a computed key leaves the string "zz" under rootDirs, which tsc allows
			// and Node iterates (Z,Z,). A scalar constant reaches no allocation site in V3's flow, and the slot
			// read is checked all the same: its narrow to an array stops on the string, at the read, on every
			// backend, before the loop hands anything out.
			if name == "record-slot-constant" {
				if string(node.stdout) != "Z,Z,\n" {
					test.Fatalf("Node printed %q, want Z,Z,", node.stdout)
				}
				for backend, got := range backends {
					if got.exitCode != 70 || len(got.stdout) != 0 || string(got.stderr) != recordSlotConstantStop {
						test.Fatalf("%s: got %#v, want exit 70 with %q", backend, got, recordSlotConstantStop)
					}
				}
				return
			}
			for backend, got := range backends {
				if !lying {
					if diff := disagreement(node, got); diff != "" {
						test.Fatalf("%s: %s; %#v", backend, diff, got)
					}
				} else {
					prefix := "before\n"
					if name == "per-read" {
						prefix = "first\n"
					}
					found := ", found number\n"
					if name == "tagged-null-lie" {
						found = ", found null\n"
					}
					switch name {
					case "storage-reference-lie":
						found = ", found reference storage\n"
					case "storage-boolean-lie":
						found = ", found boolean\n"
					case "storage-maybe-lie", "record-slot-undefined-lie":
						found = ", found undefined\n"
					}
					if strings.Contains(name, "result-lie") || name == "generic-object-lie" {
						found = ", found object\n"
					}
					if got.exitCode != 70 ||
						string(got.stdout) != prefix ||
						!strings.HasPrefix(string(got.stderr), "adamic: panic: element read failed: ") ||
						!strings.HasSuffix(string(got.stderr), found) {
						test.Fatalf("%s: wanted first-read failure before handing out the lie; got %#v", backend, got)
					}
					// Every checked stop's shape (Diagnostics, #6wfvfhm): the read in the program's own
					// words, never a path, then is not a T; expected T, found K, and both backends alike.
					if !elementStop.MatchString(string(got.stderr)) ||
						strings.Contains(string(got.stderr), "/") ||
						string(got.stderr) != string(backends["native"].stderr) {
						test.Fatalf(
							"%s: the element stop isn't in the checked-stop shape, or differs from native's: %q against %q",
							backend,
							got.stderr,
							backends["native"].stderr,
						)
					}
					if want, pinned := elementStopWords[name]; pinned && string(got.stderr) != want {
						test.Fatalf("%s: got %q, want %q", backend, got.stderr, want)
					}
					expected := ""
					if name == "generic" || name == "generic-object-lie" {
						expected = "Node"
					}
					if name == "renamed-lie" {
						expected = "Token"
					}
					if name == "object-wide" {
						expected = "object"
					}
					if expected != "" && !strings.Contains(string(got.stderr), " is not a "+expected+";") {
						test.Fatalf("%s: wrong instantiated element type in %q", backend, got.stderr)
					}
					if !strings.HasPrefix(string(node.stdout), prefix) {
						test.Fatal("panic stdout is not Node's prefix")
					}
				}
			}
			if !lying {
				if report := leaksUncached(test, program, binary); report != "" {
					test.Fatal(report)
				}
			}
		})
	}
}

// The language prelude takes strings only, so this whole-array reader stops
// before IR exists. Keep Node's success and the earlier checker stop explicit.
func TestViewArrayConsole(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs("testdata/views_v3/console.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	if got := executeWith(
		test,
		nil,
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "go", "tests", "oracle", "node", "node.mjs"),
		path,
	); got.exitCode != 0 {
		test.Fatalf("source Node: %#v", got)
	}
	_, loadError := load.Load([]string{path})
	var rejected *load.CheckError
	if !errors.As(loadError, &rejected) || !strings.Contains(loadError.Error(), "TS2345") {
		test.Fatalf("want prelude's string-only console check, got %v", loadError)
	}
}
