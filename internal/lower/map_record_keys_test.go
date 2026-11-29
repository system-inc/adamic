package lower

import (
	"bytes"
	"errors"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/leakcheck"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

const mapRecordIdentity = `type Key = Record<string, number>;
interface Holder { key: Key }
function lookup(map: Map<Key, string>, key: Key): string {
    return map.get(key) ?? "missing";
}
const first: Key = { n: 1 };
const second: Key = { n: 1 };
const copy: Key = { ...first };
const alias = first;
const holder: Holder = { key: first };
const map = new Map<Key, string>();
map.set(first, "first");
console.log(lookup(map, alias));
console.log(lookup(map, holder.key));
console.log(lookup(map, second));
console.log(lookup(map, copy));
map.set(second, "second");
map.set(alias, "updated");
for (const value of map.values()) console.log(value);
console.log(String(map.has(first)));
console.log(String(map.delete(first)));
console.log(String(map.delete(first)));
`

const mapRecordCheckedView = `type Bag = Record<string, string | number | boolean | undefined>;
interface Options {
    [name: string]: string | number | boolean | undefined;
    readonly strict?: boolean;
}
const key: Bag = { strict: true };
const view: Options = key;
const map = new Map<Bag, string>();
map.set(key, "found");
console.log(map.get(view) ?? "missing");
console.log(String(view.strict));
`

const mapRecordEntries = `type Key = Record<string, string>;
const key: Key = { name: "one" };
const other: Key = { name: "one" };
const pairs: [Key, number][] = [[key, 12]];
const fromArray = new Map<Key, number>(pairs);
const fromLiteral = new Map<Key, number>([[key, 33]]);
console.log(String(fromArray.get(key)));
console.log(String(fromLiteral.get(key)));
console.log(String(fromArray.has(other)));
`

const mapRecordOptional = `type Key = Record<string, number>;
function read(map: Map<Key, string> | undefined, key: Key): string {
    return map?.get(key) ?? "absent";
}
const key: Key = { n: 1 };
const map = new Map<Key, string>();
map.set(key, "present");
console.log(read(map, key));
console.log(read(undefined, key));
`

const mapRecordLastOwner = `type Key = Record<string, number>;
function fill(map: Map<Key, string>): void {
    const removed: Key = { amount: 1 };
    map.set(removed, "before");
    map.set(removed, "after");
    console.log(map.get(removed) ?? "missing");
    console.log(String(map.delete(removed)));
    const kept: Key = { amount: 2 };
    map.set(kept, "kept");
}
function run(): void {
    const map = new Map<Key, string>();
    fill(map);
    console.log(String(map.size));
}
run();
`

const mapRecordValueToKey = `type Key = Record<string, number>;
interface Value { key: Key }
function run(): number {
    const map = new Map<Key, Value>();
    const key: Key = { amount: 9 };
    map.set(key, { key: key });
    const value = map.get(key);
    return value === undefined ? 0 : (value.key["amount"] ?? 0);
}
console.log(String(run()));
`

const mapRecordCycle = `interface Key { [name: string]: Map<Key, number> }
function connect(map: Map<Key, number>, key: Key): void {
    map.set(key, 42);
    key["map"] = map;
}
const key: Key = {};
const map = new Map<Key, number>();
connect(map, key);
console.log(String(map.get(key)));
`

func TestMapRecordKeysByIdentity(t *testing.T) {
	t.Parallel()
	mapObjectKeysAgree(t, mapRecordIdentity, "first\nfirst\nmissing\nmissing\nupdated\nsecond\ntrue\ntrue\nfalse\n")
}

func TestMapRecordKeysThroughViewsAndEntries(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, source, want string }{
		{"checked view", mapRecordCheckedView, "found\ntrue\n"},
		{"entries", mapRecordEntries, "12\n33\nfalse\n"},
		{"optional get", mapRecordOptional, "present\nabsent\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			mapObjectKeysAgree(t, test.source, test.want)
		})
	}
}

func TestSetRecordElementsStayNotYet(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ source, element string }{
		{"const set = new Set<Record<string, number>>();", "Record<string, number>"},
		{"interface Options { [name: string]: string | number | boolean | undefined; strict?: boolean }\nconst set = new Set<Options>();", "Options"},
	} {
		_, err := lowerSourceAs(t, test.source, ".ts")
		var stop *NotYet
		want := "a Set of " + test.element + " (a Set holds strings, numbers, booleans, objects, arrays, maps or functions so far)"
		if !errors.As(err, &stop) || stop.What != want {
			t.Errorf("got %v, want NotYet %q", err, want)
		}
	}
}

func TestMapRecordKeyOwnership(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, source string }{
		{"Map holds last count", mapRecordLastOwner},
		{"value reaches key", mapRecordValueToKey},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			program := lowersAndAgreesWithNodeAs(t, test.source, ".ts")
			code := native.C(program)
			binary := filepath.Join(t.TempDir(), "sanitized")
			if err := native.Build(code, binary, native_runtime.Options{Sanitize: true}); err != nil {
				t.Fatal(err)
			}
			if report := leakcheck.Report(t, code, binary); report != "" {
				t.Fatal(report)
			}
		})
	}
}

func TestMapRecordKeyCycleSeedsGraph(t *testing.T) {
	t.Parallel()
	program := lowersAndAgreesWithNodeAs(t, mapRecordCycle, ".ts")
	if len(program.GraphTypes) == 0 {
		t.Errorf("a record key reaching its Map must seed a graph region, got %v", program.GraphTypes)
	}
	checkMapRecordCycleCleanup(t, program, mapRecordCycle)
}

const mapRecordCycleMapWrite = `interface Key { [name: string]: Map<Key, number> }
function run(): void {
    const map = new Map<Key, number>();
    const key: Key = { map };
    map.set(key, 42);
    console.log(String(map.get(key)));
}
run();
`

// The record literal only stores the fresh Map. Inserting Key into that Map is
// the fixture's sole cycle-closing write and must select Key's allocation.
// The counted run verifies that the selected allocation is freed.
func TestMapRecordKeyMapWriteSeedsGraph(t *testing.T) {
	t.Parallel()
	program := lowersAndAgreesWithNodeAs(t, mapRecordCycleMapWrite, ".ts")
	records := 0
	for _, function := range program.Functions {
		walk(function.Body, func(node any) bool {
			if literal, ok := node.(ir.RecordLiteral); ok {
				records++
				if !program.IsGraph(literal.GraphTypes) {
					t.Errorf("Key allocation is outside the graph: allocation IDs %v, selected graph IDs %v", literal.GraphTypes, program.GraphTypes)
				}
			}
			return true
		})
	}
	if records != 1 {
		t.Errorf("found %d record allocations, want the one Key allocation", records)
	}
	checkMapRecordCycleCleanup(t, program, mapRecordCycleMapWrite)
}

func checkMapRecordCycleCleanup(t *testing.T, program *ir.Program, source string) {
	t.Helper()
	want := runAgreementNode(t, writeAgreementSource(t, "main.ts", source))
	code := native.C(program)
	dir := t.TempDir()
	counted := filepath.Join(dir, "counted")
	if err := native.Build(code, counted, native_runtime.Options{Count: true}); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), counted)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	stdout, err := command.Output()
	t.Logf("counted native: error %v stdout %q stderr:\n%s", err, stdout, stderr.Bytes())
	if err != nil || !bytes.Equal(stdout, want.stdout) {
		t.Errorf("counted native disagrees with Node: error %v stdout %q; Node exit %d stdout %q", err, stdout, want.code, want.stdout)
	}
	counts := leakcheck.CountsLine.FindSubmatch(stderr.Bytes())
	if counts == nil || !bytes.Equal(counts[1], counts[2]) || string(counts[6]) != "0" {
		t.Error("want allocations equal to frees and zero values in regions")
	}

	sanitized := filepath.Join(dir, "sanitized")
	if err := native.Build(code, sanitized, native_runtime.Options{Sanitize: true}); err != nil {
		t.Fatal(err)
	}
	if report := leakcheck.Report(t, code, sanitized); report != "" {
		t.Fatal(report)
	}
}
