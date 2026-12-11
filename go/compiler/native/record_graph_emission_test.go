package native_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
)

// recordGraphSource is a graph program whose Object.values over a Record<string, Node> is stored into the
// cycle, so graphFlows plans its array (#y7wexf5). Its Object.entries stops in a graph program, since the
// plan holds a pair only through the entries array and a pair stored alone stays counted (Memory's e3 on
// #y7wexf5), so no entries array is here until #dps0kp6 plans pairs by their tuple type.
const recordGraphSource = `interface Node { name: string; next: Node[] }
function valuesOf(record: Record<string, Node>): Node[] {
 return Object.values(record);
}
const a: Node = { name: 'a' + '', next: [] };
const b: Node = { name: 'b' + '', next: [a] };
a.next.push(b);
const record: Record<string, Node> = { b: b };
a.next = valuesOf(record);
console.log(` + "`${a.next.length}`" + `);
`

var (
	// recordGraphArray is the line recordCall makes a values or entries array with (emitter_records.go).
	recordGraphArray = regexp.MustCompile(`(?m)^\s*adamic_array \*\s*(\w+) = adamic_array_make\(0, [^;]*\);$`)
	// recordGraphPairAdopted is an entries pair adopted as it's made.
	recordGraphPairAdopted = regexp.MustCompile(
		`(\w+) = adamic_graph_adopt_owned\((\w+), adamic_object_allocation_size\((\w+)\)\);`,
	)
)

// recordGraphBumps is every way emitted C raises a value's count: a retain, and a graph hold or escape of
// it as the value held, each perhaps through a cast.
func recordGraphBumps(name string) *regexp.Regexp {
	value := `(?:\([^()]*\)\s*)?` + regexp.QuoteMeta(name) + `\s*\)`
	return regexp.MustCompile(`adamic_retain\(\s*` + value + `|adamic_graph_(?:hold|escape)\([^;]*,\s*` + value)
}

// TestRecordGraphArraysAdoptedUnretained pins the order adamic_graph_adopt_owned relies on: a values or
// entries array is adopted with nothing but its own reference, since adamic_graph_adopt refuses an
// allocation whose count isn't 1 (runtime graph_regions.c:104). Between the array's making and its
// adoption, nothing may retain it; the adoption must be there at all; and each entries pair is adopted
// as it's made, as adamic_map_entries adopts a graph map's (map.c:297). Only a values array is made
// while a record's entries stops in a graph program; an entries array is held to the same if one is.
func TestRecordGraphArraysAdoptedUnretained(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "main.a")
	if writeError := os.WriteFile(path, []byte(recordGraphSource), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	checked, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	program, lowerWithOptionsError := lower.LowerWithOptions(context.Background(), checked, lower.Options{})
	if lowerWithOptionsError != nil {
		test.Fatal(lowerWithOptionsError)
	}
	if len(program.GraphTypes) == 0 {
		test.Fatal("no graph types selected: the program pins nothing of graph adoption")
	}
	code := native.C(program)
	made := recordGraphArray.FindAllStringSubmatchIndex(code, -1)
	values, entries := 0, 0
	for _, iterate := range regexp.MustCompile(`adamic_record_iterate\(`).FindAllStringIndex(code, -1) {
		// The record's walk follows the array it fills: the last array made before it is that one.
		start, name := -1, ""
		for _, match := range made {
			if match[0] < iterate[0] {
				start, name = match[0], code[match[2]:match[3]]
			}
		}
		if start < 0 {
			test.Fatalf("a record walk at byte %d with no array made before it", iterate[0])
		}
		adopt := name + " = adamic_graph_adopt_owned(" + name + ", sizeof *" + name + ");"
		end := strings.Index(code[iterate[0]:], adopt)
		if end < 0 {
			test.Errorf("the record array %s is never adopted: no %q after its walk", name, adopt)
			continue
		}
		between := code[start : iterate[0]+end]
		if bump := recordGraphBumps(name).FindString(between); bump != "" {
			test.Errorf(
				"the record array %s is retained before it's adopted (%s), so adamic_graph_adopt would refuse it:\n%s",
				name,
				bump,
				between,
			)
		}
		if !strings.Contains(between, "->tuple = true;") {
			values++
			continue
		}
		entries++
		pairs := recordGraphPairAdopted.FindAllStringSubmatch(between, -1)
		adopted := false
		for _, pair := range pairs {
			adopted = adopted ||
				pair[1] == pair[2] && pair[2] == pair[3] && strings.Contains(between, pair[1]+"->tuple = true;")
		}
		if !adopted {
			test.Errorf("the entries array %s's pairs aren't adopted as they're made:\n%s", name, between)
		}
	}
	// A function the emitter writes twice (a region's copy) walks twice; each copy is held the same.
	if values == 0 {
		test.Errorf(
			"found %d values and %d entries arrays adopted in the C, want a values array at least once",
			values,
			entries,
		)
	}
}
