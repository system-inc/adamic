package lower

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/javascript"
)

const untaggedPredicateCall = `
interface Base { marker: boolean }
function claim(value: Base): value is Target { return value.marker; }
`

const untaggedNullablePredicate = `
interface Target extends Base { value: { a: string } | null }
` + untaggedPredicateCall + `
function show(x: Base): void { if (claim(x)) console.log("accepted"); }
`

func TestCheckedPredicateUntaggedTargetAgrees(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, source, stdout string }{
		{
			"primitive fields",
			`interface Target extends Base { text: string; count: number; ready: true; optional?: boolean }
			` + untaggedPredicateCall + `
			function show(x: Base): void { if (claim(x)) console.log(x.text); }
			show({ marker: true, text: "ready", count: 3, ready: true } as Base);
			show({ marker: true, text: "unread primitive fields", count: "bad", ready: false } as Base);
		`,
			"ready\nunread primitive fields\n",
		},
		{"record", `interface Chain { message: string }
			interface Target extends Base { messageText: string | Chain }
			` + untaggedPredicateCall + `
			function show(x: Base): void {
				if (claim(x) && typeof x.messageText !== "string") console.log(x.messageText.message);
			}
			show({ marker: true, messageText: { message: "chain" } } as Base);
		`, "chain\n"},
		{"array", `interface Entry { message: string }
			interface Target extends Base { entries: readonly Entry[] }
			` + untaggedPredicateCall + `
			function show(x: Base): void { if (claim(x)) console.log(x.entries[0]!.message); }
			const entries: readonly Entry[] = [{ message: "entry" }];
			show({ marker: true, entries } as Base);
		`, "entry\n"},
		{"typeof arms", `interface Chain { message: string }
			interface Target extends Base { value: string | number | boolean | undefined | Chain }
			` + untaggedPredicateCall + `
			function show(x: Base): void { if (claim(x)) console.log("accepted"); }
			show({ marker: true, value: "text" } as Base);
			show({ marker: true, value: 3 } as Base);
			show({ marker: true, value: true } as Base);
			show({ marker: true, value: undefined } as Base);
			show({ marker: true, value: { message: "chain" } } as Base);
		`, "accepted\naccepted\naccepted\naccepted\naccepted\n"},
		{"union target", `interface A extends Base { a: { message: string } }
			interface B extends Base { b: { count: number } }
			type Target = A | B;
			` + untaggedPredicateCall + `
			function show(x: Base): void { if (claim(x)) console.log("accepted"); }
			show({ marker: true, a: { message: "left" } } as Base);
			show({ marker: true, b: { count: 3 } } as Base);
		`, "accepted\naccepted\n"},
		{"library map", `interface Target extends Base { names: Map<string, number> }
			` + untaggedPredicateCall + `
			function show(x: Base): void { if (claim(x)) console.log("accepted"); }
			const names = new Map<string, number>();
			names.set("alpha", 3);
			show({ marker: true, names } as Base);
		`, "accepted\n"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			program := lowersAndAgreesWithNodeAs(test, row.source, ".ts")
			if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != row.stdout || stderr != "" {
				test.Fatalf("native: exit %d, stdout %q, stderr %q; want 0 and %q", code, stdout, stderr, row.stdout)
			}
		})
	}
}

func TestCheckedPredicateUntaggedNullableUnionStaysPending(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, value string }{
		{"null", "null"},
		{"record", `{ a: "x" }`},
		{"number", "3"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := untaggedNullablePredicate + "show({ marker: true, value: " + row.value + " } as Base);"
			path := writeAgreementSource(test, "main.ts", source)
			node := runAgreementNode(test, path)
			if node.code != 0 || string(node.stdout) != "accepted\n" || len(node.stderr) != 0 {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", node.code, node.stdout, node.stderr)
			}
			_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
			var pending *NotYet
			const want = "checked predicate overload target Target"
			if !errors.As(lowerSourceAsError, &pending) || pending.What != want {
				test.Fatalf("want NotYet %q, got %v", want, lowerSourceAsError)
			}
		})
	}
}

func TestCheckedPredicateUntaggedCallableUnionStaysPending(test *testing.T) {
	test.Parallel()
	source := `interface Target extends Base { value: { a: string } | (() => void) }` + untaggedPredicateCall + `
	function show(x: Base): void { if (claim(x)) console.log("accepted"); }
	show({ marker: true, value: { a: "x" } } as Base);
	`
	path := writeAgreementSource(test, "main.ts", source)
	node := runAgreementNode(test, path)
	if node.code != 0 || string(node.stdout) != "accepted\n" || len(node.stderr) != 0 {
		test.Fatalf("source Node: exit %d, stdout %q, stderr %q", node.code, node.stdout, node.stderr)
	}
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	var pending *NotYet
	const want = "checked predicate overload target Target"
	if !errors.As(lowerSourceAsError, &pending) || pending.What != want {
		test.Fatalf("want NotYet %q, got %v", want, lowerSourceAsError)
	}
}

func TestCheckedPredicateUntaggedTargetStopsAtRead(test *testing.T) {
	test.Parallel()
	const header = `interface Entry { text: string }`
	const record = `interface Target extends Base { entry: Entry; optional?: boolean }`
	for _, row := range []struct{ name, source, diagnostic string }{
		{"record", header + record + untaggedPredicateCall + `
			function show(x: Base): void { if (claim(x)) console.log(String(x.entry.text.length)); }
			show({ marker: true, entry: { text: 12 } } as Base);
		`, "field read failed: x.entry.text"},
		{"callee", header + record + untaggedPredicateCall + `
			function read(x: Target): number { return x.entry.text.length; }
			function show(x: Base): void { if (claim(x)) console.log(String(read(x))); }
			show({ marker: true, entry: { text: 12 } } as Base);
		`, "field read failed: x.entry.text"},
		{"array", header + `interface Target extends Base { entries: readonly Entry[] }` + untaggedPredicateCall + `
			function show(x: Base): void { if (claim(x)) console.log(String(x.entries[0]!.text.length)); }
			const entries: readonly { text: number }[] = [{ text: 12 }];
			show({ marker: true, entries } as Base);
		`, "element read failed: x.entries[0]"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			path := writeAgreementSource(test, "main.ts", row.source)
			node := runAgreementNode(test, path)
			if node.code != 0 || string(node.stdout) != "undefined\n" || len(node.stderr) != 0 {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", node.code, node.stdout, node.stderr)
			}
			brandedStopsProgram(test, lowerAgreementEntry(test, path), "adamic: panic: "+row.diagnostic)
		})
	}
}

func TestCheckedPredicateUntaggedTargetKeptStops(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, types, want string }{
		{
			"method",
			`interface WithMethod { act(): void } interface Target extends Base { item: WithMethod }`,
			"a required field holding an untagged record (Target)",
		},
		{
			"optional undefined-only field",
			`interface Target extends Base { item?: undefined }`,
			"checked predicate overload target Target",
		},
		{
			"callable",
			`type Callable = () => number; interface Target extends Base { item: Callable }`,
			"checked predicate overload target Target",
		},
		{
			"empty intersection",
			`type Target = { item: "left" } & { item: "right" };`,
			"checked predicate overload target",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := row.types +
				untaggedPredicateCall +
				`function show(x: Base): void { if (claim(x)) console.log("yes"); } show({ marker: true });`
			_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
			if lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), row.want) {
				test.Fatalf("want %q, got %v", row.want, lowerSourceAsError)
			}
		})
	}
}

// The Map field can be left unread. The shared view engine still refuses a read.
func TestCheckedPredicateUntaggedMapReadStaysUnsupported(test *testing.T) {
	test.Parallel()
	source := `interface Target extends Base { names: Map<string, number> }
		` + untaggedPredicateCall + `
		function show(x: Base): void { if (claim(x)) console.log(String(x.names.get("alpha"))); }
		const names = new Map<string, number>();
		names.set("alpha", 3);
		show({ marker: true, names } as Base);
	`
	path := writeAgreementSource(test, "main.ts", source)
	node := runAgreementNode(test, path)
	if node.code != 0 || string(node.stdout) != "3\n" || len(node.stderr) != 0 {
		test.Fatalf("source Node: exit %d, stdout %q, stderr %q", node.code, node.stdout, node.stderr)
	}
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	const want = "refuses checked view read of field names with unsupported collection contract"
	if lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), want) {
		test.Fatalf("want %q, got %v", want, lowerSourceAsError)
	}
}

func TestCheckedPredicateUntaggedSetAgrees(test *testing.T) {
	test.Parallel()
	const source = `interface Narrow { value: Set<number> } function claim(value: {value:Set<number>|string}): value is Narrow {return true;} claim({value:"text"});`
	path := writeAgreementSource(test, "main.ts", source)
	want := runAgreementNode(test, path)
	if want.code != 0 || len(want.stdout) != 0 || len(want.stderr) != 0 {
		test.Fatalf("source Node: exit %d, stdout %q, stderr %q", want.code, want.stdout, want.stderr)
	}
	program := lowerAgreementEntry(test, path)
	generated := filepath.Join(test.TempDir(), "generated.mjs")
	if writeError := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	got := runAgreementNode(test, generated)
	if got.code != want.code || string(got.stdout) != string(want.stdout) || string(got.stderr) != string(want.stderr) {
		test.Fatalf("JavaScript: exit %d, stdout %q, stderr %q", got.code, got.stdout, got.stderr)
	}
	if code, stdout, stderr := brandedNative(
		test,
		program,
	); code != want.code || stdout != string(want.stdout) || stderr != string(want.stderr) {
		test.Fatalf("native: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}
