package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
)

const sentinelPrelude = `interface AuditSymbol { symbol: string }
interface AuditType { type: number }
const shared: never[] = [] as never[];
`

const sentinelHolders = `const symbols: AuditSymbol[] = shared;
const types: AuditType[] = shared;
`

const sentinelRead = "console.log(`${symbols === shared}:${types === shared}:${symbols.length}:${types.length}`);\n"

const sentinelPush = `types.push({ type: 7 });
`

func TestSentinelWriteRefused(t *testing.T) {
	t.Parallel()
	_, err := lowerTypeScriptAssertionSource(t, sentinelPrelude+sentinelHolders+sentinelPush+sentinelRead)
	assertSentinelRefusal(t, err, ":4:32:", "AuditSymbol[]", "AuditSymbol", "array write reaches sentinel allocation")
}

func TestSentinelWithoutWriteAgrees(t *testing.T) {
	t.Parallel()
	program := lowersAndAgreesWithNodeAs(t, sentinelPrelude+sentinelHolders+sentinelRead, ".ts")
	accessorReachNative(t, program, "true:true:0:0\n")
}

func TestSentinelEntryReturnRefused(t *testing.T) {
	t.Parallel()
	_, err := lowerTypeScriptAssertionSource(t, sentinelPrelude+"export function getTypes(): AuditType[] { return shared; }\n")
	assertSentinelRefusal(t, err, ":4:50:", "AuditType[]", "AuditType", "array may leave the program")
}

func TestSentinelDoesNotHideNullishArmRefusal(t *testing.T) {
	t.Parallel()
	_, err := lowerTypeScriptAssertionSource(t, sentinelPrelude+`interface NarrowAuditType extends AuditType { extra: number }
function pick(x: NarrowAuditType[] | undefined): AuditType[] { return x ?? shared; }
`)
	var sentinel *sentinelWriteRefusal
	var refused *Refused
	if errors.As(err, &sentinel) || !errors.As(err, &refused) || !strings.Contains(refused.What, "can write AuditType where NarrowAuditType is read") {
		t.Fatalf("want the independent refusal of the left operand, got %v", err)
	}
}

func TestSentinelIgnoresTypedArrayWrite(t *testing.T) {
	t.Parallel()
	source := sentinelPrelude + `const types: AuditType[] = shared;
const bytes = new Uint8Array(1);
bytes[0] = 7;
` + "console.log(`${types.length}:${bytes[0]}`);\n"
	program := lowersAndAgreesWithNodeAs(t, source, ".ts")
	accessorReachNative(t, program, "0:7\n")
}

func assertSentinelRefusal(t *testing.T, err error, location, view, element, reason string) {
	t.Helper()
	var sentinel *sentinelWriteRefusal
	var refused *Refused
	if !errors.As(err, &sentinel) || !errors.As(err, &refused) {
		t.Fatalf("want sentinel refusal, got %v", err)
	}
	if sentinel.reason != reason {
		t.Fatalf("sentinel reason = %q, want %q", sentinel.reason, reason)
	}
	want := "main.ts" + location + operandLandingInvariant("never[]", view, element, "never")
	if !strings.HasSuffix(err.Error(), want) {
		t.Fatalf("got %v, want it to end with %q", err, want)
	}
}

// Two layouts sharing a field name at different types: a number pushed through Counted[] would be read as a
// string through Named[]. Refused at the view. With checkSentinelWrites' call taken out, the same program
// lowers and natively reads the number as a string (sentinel_writes.mutants.md).
func TestSentinelSharedFieldWriteRefused(t *testing.T) {
	t.Parallel()
	_, err := lowerTypeScriptAssertionSource(t, `interface Named { name: string }
interface Counted { name: number }
const shared: never[] = [] as never[];
const names: Named[] = shared;
const counts: Counted[] = shared;
counts.push({ name: 7 });
const first = names[0];
console.log(String(first === undefined ? -1 : first.name.length));
`)
	assertSentinelRefusal(t, err, ":4:24:", "Named[]", "Named", "array write reaches sentinel allocation")
}

// unshift and copyWithin write the receiver through no IR node of their own: they lower through library helpers
// (array_call_arguments.go's arrayInsertArguments, library_array.go's libraryArrayCopyWithin), so each is caught
// only by the helper's own array write on its parameter, in a running function the pass walks. Each refuses the
// shared array at the first view (Compiler's condition, #k8ed1f2). shift lowers nowhere on main: it stops first as
// an inherited member read as a field, so its row pins that stop, and it goes red the day shift lowers, to ask then
// whether this pass sees its write.
func TestSentinelLibraryWritesRefused(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, write string }{
		{"unshift", "types.unshift({ type: 7 });\n"},
		{"copyWithin", "types.copyWithin(0, 0);\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := lowerTypeScriptAssertionSource(t, sentinelPrelude+sentinelHolders+test.write+sentinelRead)
			assertSentinelRefusal(t, err, ":4:32:", "AuditSymbol[]", "AuditSymbol", "array write reaches sentinel allocation")
		})
	}
	t.Run("shift", func(t *testing.T) {
		t.Parallel()
		_, err := lowerTypeScriptAssertionSource(t, sentinelPrelude+sentinelHolders+"types.shift();\n"+sentinelRead)
		var sentinel *sentinelWriteRefusal
		if err == nil || errors.As(err, &sentinel) || !strings.Contains(err.Error(), "main.ts:6:1: Adamic 0.1 refuses inherited library member shift read as an own field") {
			t.Fatalf("want shift's own stop at main.ts:6:1, before any write lowers, got %v", err)
		}
	})
}

// In a first link, each view of the shared array awaits the whole-program check: one row a site, a NotYet under
// sentinelAwaitingReason with phase checkSentinelWrites and no unit, which traps nothing, so the site is neither
// clear nor refused (Adamic's ruling of Nov 30). The second program's writer pushes through the AuditType view and
// then stops at Math.random, so its trap stubs the push away, and a verdict over what's left would read the shared
// array as never written: the sites would read as cleared by a write the stub hid.
func TestFirstLinkSentinelSitesAwait(t *testing.T) {
	t.Parallel()
	awaiting := []ir.Trap{
		{Kind: "NotYet", Reason: sentinelAwaitingReason, Site: "main.ts:4:32", Phase: "checkSentinelWrites"},
		{Kind: "NotYet", Reason: sentinelAwaitingReason, Site: "main.ts:5:28", Phase: "checkSentinelWrites"},
	}
	writer := "function writer(): number {\n\ttypes.push({ type: 7 });\n\treturn Math.random();\n}\n"
	for _, test := range []struct {
		name, source string
		want         []ir.Trap
	}{
		{"no write", sentinelPrelude + sentinelHolders + sentinelRead, awaiting},
		{"trapped writer", sentinelPrelude + sentinelHolders + writer + sentinelRead + "console.log(`${writer()}`);\n",
			append([]ir.Trap{{Kind: "NotYet", Reason: "Math.random", Site: "main.ts:8:9", Unit: "main.ts writer", Phase: "Body"}}, awaiting...)},
	} {
		program, err := lowerFirstLinkTS(t, test.source, true)
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		rows := firstLinkLocalSites(program)
		if len(rows) != len(test.want) {
			t.Fatalf("%s: Traps = %+v, want %+v", test.name, rows, test.want)
		}
		for index, row := range rows {
			want := test.want[index]
			if row.Kind != want.Kind || row.Reason != want.Reason || row.Site != want.Site || row.Unit != want.Unit || row.Phase != want.Phase || row.Suspect || row.Echo {
				t.Errorf("%s: Traps[%d] = %+v, want %+v", test.name, index, row, want)
			}
		}
		if len(program.TrapJudgmentsAbandoned) != 0 || len(program.TrapRewritesSkipped) != 0 {
			t.Errorf("%s: abandoned %+v, skipped %q, want neither", test.name, program.TrapJudgmentsAbandoned, program.TrapRewritesSkipped)
		}
		// An awaiting row traps no unit: Main holds no stub, and with no trapped writer no function holds one.
		stubs := 0
		stubbed := func(node any) bool {
			if stub, ok := node.(ir.Panic); ok && stub.Trap {
				stubs++
			}
			return true
		}
		walk(program.Main, stubbed)
		if len(test.want) == len(awaiting) {
			for _, function := range program.Functions {
				walk(function.Body, stubbed)
			}
		}
		if stubs != 0 {
			t.Errorf("%s: %d trap stubs where only awaiting rows were recorded", test.name, stubs)
		}
	}
}
