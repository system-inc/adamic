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

// widenedGatherHead is what every program here views: Lit, a Node with a say Node lacks, so a value cast to Lit
// and read through Says is a read of a method a checked view lied about, which checkViewWidenedReads finds
// (view_widened_method.ts).
const widenedGatherHead = "interface Node { readonly kind: number; readonly pos: number; }\n" +
	"interface Lit extends Node { readonly kind: 9; readonly say: () => string; }\n" +
	"interface Says { readonly say: () => string; }\n" +
	"const v = { kind: 9, pos: 1, say: (): string => 'five' };\n"

// widenedGatherRelay is two findings of checkViewWidenedReads, the second there only through the first's unit:
// show casts v to Lit and reads say through Says, at main.ts:5, then hands the cast value to relay, whose read of
// say, at main.ts:6, holds it only by that call, as main hands relay a plain Says. Tail ends show's block.
func widenedGatherRelay(tail string) string {
	return widenedGatherHead +
		"function show(n: Node): void { if (n.kind === 9) { const l = n as Lit; const s: Says = l; " +
		"console.log(s.say()); console.log(relay(l));" +
		tail +
		" } }\n" +
		"function relay(s: Says): string { return s.say(); }\n" +
		"show(v);\n" +
		"console.log(relay({ say: (): string => 'plain' }));\n"
}

// widenedGatherSays is count findings of checkViewWidenedReads, each in a function of its own: show hands the
// cast value to say0, say1 and on, each reading say through Says.
func widenedGatherSays(count int) string {
	var source strings.Builder
	source.WriteString(widenedGatherHead)
	calls := ""
	for index := range count {
		fmt.Fprintf(&source, "function say%d(s: Says): string { return s.say(); }\n", index)
		calls += fmt.Sprintf(" console.log(say%d(l));", index)
	}
	source.WriteString(
		"function show(n: Node): void { if (n.kind === 9) { const l = n as Lit;" + calls + " } }\nshow(v);\n",
	)
	return source.String()
}

// TestViewWidenedReadsLowerAsBefore writes what a lowering other than a first-link one makes of each program here
// and of the dispatched view's two shapes: the stop's type and text, or the emitted C and JavaScript, each with its
// temporary directory taken out. The gate's job names the file in ADAMIC_VIEW_WIDENED_DUMP before and after a
// change to checkViewWidenedReads and compares them byte for byte (#vkfjcc1, Compiler's condition 2). With none
// named it writes into its own temporary directory, so alone it holds that each program lowers or stops and emits.
func TestViewWidenedReadsLowerAsBefore(test *testing.T) {
	test.Parallel()
	path := os.Getenv("ADAMIC_VIEW_WIDENED_DUMP")
	if path == "" {
		path = filepath.Join(test.TempDir(), "dump.txt")
	}
	var dump strings.Builder
	for _, row := range []struct{ name, source string }{
		{"relay", widenedGatherRelay("")},
		{"says", widenedGatherSays(3)},
		{"dispatched", dispatchedViewProgram("5", true)},
		{"undispatched", dispatchedViewProgram("5", false)},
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
