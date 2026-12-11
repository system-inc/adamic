package lower

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/native"
)

// cyclesGatherLink is a Link whose next join writes from a parameter, a write fresh.go can't prove, so Link seeds
// a graph region wherever join's write is live code, and JSON.stringify of a value that can reach a Link stops in
// jsonReferenceReach, "a graph type whose values may form a cycle".
const cyclesGatherLink = "interface Link {\n    next: Link | undefined;\n}\n"

// cyclesGatherArms is findings in two arms of findCycles, each in a unit of its own: graphTypes' forwarded-frame
// refusal at make0's and make1's callbacks, and jsonReferenceReach's stop at show's JSON.stringify of a Link,
// which join, closing first on itself, makes a graph type.
func cyclesGatherArms() string {
	return cyclesGatherLink +
		"function join(a: Link, b: Link): void {\n    a.next = b;\n}\n" +
		"function show(a: Link): void {\n    console.log(String(JSON.stringify(a)));\n}\n" +
		strings.ReplaceAll(forwardedCycle(""), "make", "make0") +
		strings.ReplaceAll(forwardedCycle(""), "make", "make1") +
		"const first: Link = { next: undefined };\njoin(first, first);\nshow(first);\nconsole.log(`${make0() + make1()}`);\n"
}

// cyclesGatherPartial is a graph only a trapped unit's code makes, which a later arm reads: trapped's c, a
// captured unknown parameter, stops graphTypes' loose-slot judgment, and trapped's own join of a to b makes Link a
// graph type, so its JSON.stringify of a and live's of copy stop in jsonReferenceReach. trapped's made, live's copy
// and keep's held are allocations, so a site numbering made while trapped's and live's code is in the program
// shifts keep's. Tail ends trapped's return, and live ends its print with liveTail.
func cyclesGatherPartial(tail, liveTail string) string {
	return cyclesGatherLink +
		"function trapped(c: unknown, a: Link, b: Link): number {\n    const read = (): unknown => c;\n" +
		"    const made: Link = { next: b };\n    a.next = b;\n" +
		"    console.log(String(JSON.stringify(a)) + String(made.next === a));\n" +
		"    return read() === undefined ? " +
		tail +
		" : 1;\n}\n" +
		"function live(a: Link): void {\n    const copy: Link = { next: a };\n" +
		"    console.log(String(JSON.stringify(copy))" +
		liveTail +
		");\n}\n" +
		"function keep(a: Link): boolean {\n    const held: Link = { next: a };\n    return held.next === a;\n}\n" +
		"const first: Link = { next: undefined };\nlive(first);\nconsole.log(`${trapped(0, first, { next: undefined })} ${keep(first)}`);\n"
}

// TestFindCyclesLowerAsBefore writes what a lowering other than a first-link one makes of each program here and of
// a few more cycle programs: the stop's type and text, or the emitted C and JavaScript, each with its temporary
// directory taken out. The gate's job names the file in ADAMIC_FIND_CYCLES_DUMP before and after a change to
// findCycles and compares them byte for byte (Compiler's condition 4). With none named it writes into its own
// temporary directory, so alone it holds that each program lowers or stops and emits.
func TestFindCyclesLowerAsBefore(test *testing.T) {
	test.Parallel()
	path := os.Getenv("ADAMIC_FIND_CYCLES_DUMP")
	if path == "" {
		path = filepath.Join(test.TempDir(), "dump.txt")
	}
	var dump strings.Builder
	for _, row := range []struct{ name, source string }{
		{"arms", cyclesGatherArms()},
		{"partial", cyclesGatherPartial("0", "")},
		{"stubbed", cyclesGatherPartial("Math.random()", " + String(Math.random())")},
		{"forwarded", forwardedCycle("") + "console.log(`${make()}`);\n"},
		{"graph", cyclesGatherLink +
			"function join(a: Link, b: Link): void {\n    a.next = b;\n}\nconst first: Link = { next: undefined };\njoin(first, first);\nconsole.log(`${first.next === undefined}`);\n"},
		{"catch", firstLinkCatchBinding("live", "0") + "console.log(`${live()}`);\n"},
		{"loose", looseHolder +
			"function copy(holder: Holder): Holder {\n    return { ...holder };\n}\nconsole.log(String(copy({ x: 1, data: 0 }).x));\n"},
	} {
		file := writeAgreementSource(test, "main.ts", row.source)
		loaded, loadError := load.Load([]string{file})
		if loadError != nil {
			test.Fatalf("%s: Load: %v", row.name, loadError)
		}
		program, lowerError := Lower(context.Background(), loaded)
		var lowered string
		if lowerError != nil {
			lowered = fmt.Sprintf("stop %T: %s\n", lowerError, lowerError)
		} else {
			lowered = native.C(program) + "\n" + javascript.JavaScript(program) + "\n"
		}
		fmt.Fprintf(
			&dump,
			"== %s\n%s",
			row.name,
			strings.ReplaceAll(lowered, filepath.Dir(file)+string(filepath.Separator), ""),
		)
	}
	if writeError := os.WriteFile(path, []byte(dump.String()), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}
