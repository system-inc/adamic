package native

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// Uniform slots hold across structural literals, extra fields, and generic representations.
// Reordered layouts, including a spread's synthesized undefined layout, must still use lookup.
func TestUniformFieldsMatchNode(test *testing.T) {
	test.Parallel()
	const source = `class Position {
    steady = 1;
    label = 'position'.repeat(2);
    step(): number { this.steady += 2; return this.steady; }
}
class Other {
    steady = 10;
    label = 'other'.repeat(2);
    extra = 99;
}
function advance(point: { steady: number; label: string }): string {
    point.steady += 3;
    point.label += '!';
    return point.label + ':' + point.steady.toString();
}
const position = new Position();
const other = new Other();
const literal = { steady: 20, label: 'literal'.repeat(2), tail: false };
console.log([position.step().toString(), advance(position), advance(other), advance(literal)].join(" "));
class Box<Item> {
    value: Item;
    constructor(value: Item) { this.value = value; }
}
const numberBox = new Box<number>(42);
const stringBox = new Box<string>('boxed'.repeat(2));
console.log(numberBox.value.toString() + " " + stringBox.value);
function pair(point: { left: number; right: number }): number {
    point.left += 10;
    return point.left * 100 + point.right;
}
const first = { left: 1, right: 2 };
const reversed = { right: 3, left: 4 };
const third = { left: 5, right: 6 };
console.log([pair(first), pair(reversed), pair(third)].join(" "));
interface Empty { readonly emptyLeft: number | undefined; readonly emptyRight?: number | undefined; }
function makeEmpty(): Empty | undefined { return undefined; }
const empty = makeEmpty();
const spread = { ...empty, emptyLeft: 7 };
const full: Empty = { emptyLeft: 8, emptyRight: 9 };
function show(value: Empty): void { console.log([value.emptyLeft ?? -1, value.emptyRight ?? -2].join(" ")); }
show(spread);
show(full);
function absent(): Position | undefined { return undefined; }
const missing = absent();
console.log((missing?.steady ?? -3).toString());
`
	directory := test.TempDir()
	path := filepath.Join(directory, "fields.ts")
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	loaded, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	program, lowerError := lower.Lower(context.Background(), loaded)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	generated := C(program)
	// Semantic parity alone would also pass if the optimization disappeared entirely.
	lookup := func(name string) bool {
		return regexp.MustCompile(
			`adamic_object_(?:data_)?field\([^\n]+, ` + strconv.Quote(name) + `, &adamic_cache_`,
		).MatchString(generated)
	}
	// Required reads keep the uniform-slot proof, behind the shape guard whose miss is the checked
	// lookup (uniformFieldGuard, #8nj5pn4), so a read's only lookup is a guard's fallback. Writes also
	// guard presence and may contain a checked fallback in their slot declaration.
	readLines := []string{}
	for _, line := range strings.Split(generated, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "adamic_value *") {
			readLines = append(readLines, line)
		}
	}
	readLookup := func(name string) bool {
		lookups := regexp.MustCompile(`adamic_object_(?:data_)?field\([^\n]+?, ` +
			regexp.QuoteMeta(strconv.Quote(name)) +
			`, &adamic_cache_\w+\)`)
		fallbacks := regexp.MustCompile(`->slots\[\d+\]\) : adamic_object_data_field\(\w+, ` +
			regexp.QuoteMeta(strconv.Quote(name)) +
			`, &adamic_cache_\w+\)`)
		for _, line := range readLines {
			if len(lookups.FindAllString(line, -1)) > len(fallbacks.FindAllString(line, -1)) {
				return true
			}
		}
		return false
	}
	guardedRead := func(name string) bool {
		slot := regexp.MustCompile(
			`\? \(&ADAMIC_UNIFORM_OBJECT\(\w+, ` + regexp.QuoteMeta(strconv.Quote(name)) + `\)->slots\[\d+\]\) : `,
		)
		for _, line := range readLines {
			if slot.MatchString(line) {
				return true
			}
		}
		return false
	}
	if readLookup("steady") || readLookup("label") || !guardedRead("steady") || !guardedRead("label") {
		test.Fatal("uniform reads still use shape lookup, or lost their guarded slot")
	}
	if !lookup("left") || !lookup("emptyLeft") {
		test.Fatal("conflicting layouts lost their lookup fallback")
	}
	want := runWithInput(test, "", "node", "--disable-warning=ExperimentalWarning", path)
	for _, sanitize := range []bool{false, true} {
		binary := filepath.Join(directory, "fields")
		if buildError := Build(generated, binary, native_runtime.Options{Sanitize: sanitize}); buildError != nil {
			test.Fatal(buildError)
		}
		if got := runWithInput(test, "", binary); got != want {
			test.Fatalf("sanitize %v: native %q; Node %q", sanitize, got, want)
		}
	}
}

// A new runtime-created shape must not silently bypass the whole-program layout proof. Every .c file is
// read, and every header that declares a shape: an _impl.h is part of the translation unit that
// includes it (async_host_impl.h, node_fs_watch_impl.h and timers_impl.h, whose shapes this once
// missed). Mutant: a field of an _impl.h shape renamed to one the proof holds at another slot
// (timers_impl.h's "#identity" as "message") turns this red.
func TestRuntimeFieldLayoutsAreIncluded(test *testing.T) {
	test.Parallel()
	namesPattern := regexp.MustCompile(`static const char \*const (\w+)\[\] = \{([^}]*)\};`)
	shapePattern := regexp.MustCompile(`static const adamic_shape \w+(?:\[\])? = \{([^;]*)\};`)
	fieldPattern := regexp.MustCompile(`"([^"]*)"`)
	offsets := uniformFieldOffsets(&ir.Program{})
	files, readDirectoryError := native_runtime.Sources.ReadDir("c")
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	checked := 0
	headers := []string{}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".c") && !strings.HasSuffix(file.Name(), ".h") {
			continue
		}
		contents, readFileError := native_runtime.Sources.ReadFile("c/" + file.Name())
		if readFileError != nil {
			test.Fatal(readFileError)
		}
		source := string(contents)
		if strings.HasSuffix(file.Name(), ".h") {
			if !strings.Contains(source, "static const adamic_shape ") {
				continue
			}
			headers = append(headers, file.Name())
		}
		names := map[string][]string{}
		for _, array := range namesPattern.FindAllStringSubmatch(source, -1) {
			for _, field := range fieldPattern.FindAllStringSubmatch(array[2], -1) {
				names[array[1]] = append(names[array[1]], field[1])
			}
		}
		shapes := shapePattern.FindAllStringSubmatch(source, -1)
		if len(shapes) != strings.Count(source, "static const adamic_shape ") {
			test.Fatalf("%s: unrecognized runtime shape declaration", file.Name())
		}
		for _, declaration := range shapes {
			initializers := []string{declaration[1]}
			if strings.Contains(declaration[1], "{") {
				initializers = nil
				for _, initializer := range regexp.MustCompile(`\{([^{}]*)\}`).FindAllStringSubmatch(
					declaration[1],
					-1,
				) {
					initializers = append(initializers, initializer[1])
				}
			}
			for _, initializer := range initializers {
				parts := strings.Split(initializer, ",")
				if len(parts) != 5 {
					test.Fatalf("%s: unrecognized runtime shape %s", file.Name(), initializer)
				}
				count, parseError := strconv.Atoi(strings.TrimSpace(parts[0]))
				fields := names[strings.TrimSpace(parts[1])]
				if parseError != nil || count != len(fields) {
					test.Fatalf("%s: unrecognized runtime fields %s", file.Name(), initializer)
				}
				for index, name := range fields {
					if offset, found := offsets[name]; !found || (offset != index && offset != -1) {
						test.Fatalf(
							"%s: runtime field %q at %d is absent or conflicting in the layout proof",
							file.Name(),
							name,
							index,
						)
					}
				}
				checked++
			}
		}
	}
	if checked == 0 {
		test.Fatal("no runtime shapes checked")
	}
	for _, header := range []string{"async_host_impl.h", "node_fs_watch_impl.h", "timers_impl.h"} {
		if !slices.Contains(headers, header) {
			test.Errorf("%s declares a runtime shape, but its layout wasn't checked", header)
		}
	}
	test.Logf("%d runtime layouts included, headers among them: %s", checked, strings.Join(headers, ", "))
}

// A name the runtime's layouts hold at one slot, or held, keeps a program's own field of that name by name when its
// literals put it elsewhere. kind is in the list with no layout to hold it: with its line gone a program's kind past
// slot 0 reads through a shape check per literal, 190 times slower at 400 shapes (J-ybk006e), and every program still
// prints the same. label, a name the list doesn't hold, keeps its slot, so the two differ only by the list. Mutant:
// the "kind": 0 line removed, so kind has a uniform slot.
func TestProgramFieldsNamedAsRuntimeFieldsStayByName(test *testing.T) {
	test.Parallel()
	held := []ir.Field{{Name: "label"}, {Name: "kind"}, {Name: "text"}}
	offsets := uniformFieldOffsets(&ir.Program{Classes: []ir.Class{{Literal: true, PublicFields: held}}})
	for name, want := range map[string]int{"label": 0, "kind": -1, "text": -1} {
		if got, found := offsets[name]; !found || got != want {
			test.Errorf("%s: offset %d, found %v, want %d", name, got, found, want)
		}
	}
}

func TestRegexProgramsKeepCheckedFieldReads(test *testing.T) {
	test.Parallel()
	const source = `const value={uniform:42};console.log(value.uniform.toString());console.log(/(?<uniform>x)/.exec('x')?.groups?.uniform ?? 'missing');`
	directory := test.TempDir()
	path := filepath.Join(directory, "regex-fields.ts")
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	loaded, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	program, lowerError := lower.Lower(context.Background(), loaded)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	generated := C(program)
	if !regexp.MustCompile(`adamic_object_(?:data_)?field\([^\n]+, "uniform", &adamic_cache_`).MatchString(generated) {
		test.Fatal("regex program specialized a field before named-group layouts entered the proof")
	}
	want := runWithInput(test, "", "node", "--disable-warning=ExperimentalWarning", path)
	for _, sanitize := range []bool{false, true} {
		binary := filepath.Join(directory, "regex-fields")
		if buildError := Build(generated, binary, native_runtime.Options{Sanitize: sanitize}); buildError != nil {
			test.Fatal(buildError)
		}
		if got := runWithInput(test, "", binary); got != want {
			test.Fatalf("sanitize %v: native %q; Node %q", sanitize, got, want)
		}
	}
}

// Fixed layouts cannot yet create a missing optional property. Preserve the explicit
// failure instead of turning this already unsupported write into an out-of-bounds store.
// This is a safety fixture, not a claim of Node parity: Node creates the field. A literal typed
// Optional that leaves missing out has no slot for it, and it reaches the write, so stage 0 refuses
// the write rather than let it reach the runtime's missing-slot panic, which stays behind it in
// object.c. An object reaching set with no such type is refused earlier, as optional widening.
func TestOptionalWriteMissingSlotRemainsChecked(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs("testdata/field_write_absent.a")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	source, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	wantNode := runWithInput(test, string(source), "node", "--disable-warning=ExperimentalWarning", "-e",
		"const fs=require('fs'),m=require('module'); eval(m.stripTypeScriptTypes(fs.readFileSync(0,'utf8')))")
	if wantNode != "2\n2\n" {
		test.Fatalf("Node changed missing-property semantics: %q", wantNode)
	}
	loaded, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	_, lowerError := lower.Lower(context.Background(), loaded)
	var notYet *lower.NotYet
	if !errors.As(lowerError, &notYet) || !strings.Contains(
		lowerError.Error(),
		"field_write_absent.a:5:2: stage 0 can't lower writing a possibly absent optional own field, where a value reaching it is built as Optional without missing yet",
	) {
		test.Fatalf("missing-slot write must be refused before it reaches C, got %v", lowerError)
	}
}
