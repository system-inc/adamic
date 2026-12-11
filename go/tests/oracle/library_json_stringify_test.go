package oracle

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
)

// These operations remain refused. Object references, including structural views and arrays of
// objects, are held to Node by TestJsonObjectsAgreeWithNode through allocation metadata.
func TestJsonStringifyRefusals(test *testing.T) {
	test.Parallel()
	cases := []struct{ name, source, reason string }{
		{"parse", `JSON.parse('{"n":1}');`, "result's type can't be proven from the text"},
		{"toJSON", `JSON.stringify({ toJSON: () => 7 });`, "toJSON semantics"},
		{
			"replacer_function",
			`JSON.stringify(7, (key: string, value: number) => value);`,
			"callback must have a proven type",
		},
		{"prototype", `JSON.stringify({ __proto__: null });`, "__proto__ semantics"},
		{"duplicate", `JSON.stringify({ x: 1, x: 2 });`, "JSON.stringify duplicate literal keys"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), "probe.ts")
			if writeError := os.WriteFile(path, []byte(testCase.source), 0o600); writeError != nil {
				test.Fatal(writeError)
			}
			program, loadError := load.Load([]string{path})
			if loadError != nil {
				// The checker itself refuses duplicate keys before lowering.
				if testCase.name == "duplicate" && strings.Contains(loadError.Error(), "TS1117") {
					return
				}
				test.Fatal(loadError)
			}
			_, lowerError := lower.Lower(context.Background(), program)
			if lowerError == nil || !strings.Contains(lowerError.Error(), testCase.reason) {
				test.Fatalf("want refusal containing %q, got %v", testCase.reason, lowerError)
			}
			if testCase.name == "parse" &&
				!strings.Contains(lowerError.Error(), "checked parse against a declared type is a later design") {
				test.Fatalf("parse refusal omitted its later design: %v", lowerError)
			}
		})
	}
}

// Ruling: Adamic.md#library.json-stringify-result.
func TestJsonStringifyResultMayBeUndefined(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "probe.ts")
	// Even a serializable argument is not used as a license to lie in the public declaration.
	if writeError := os.WriteFile(
		path,
		[]byte(`const result: string = JSON.stringify(undefined); console.log(result);`),
		0o600,
	); writeError != nil {
		test.Fatal(writeError)
	}
	_, loadError := load.Load([]string{path})
	if loadError == nil || !strings.Contains(loadError.Error(), "undefined") {
		test.Fatalf("want the checker to require handling stringify's undefined result, got %v", loadError)
	}
}

// This mutant compiles, exits zero, and leaks nothing. Only the independent Node comparison can
// notice that the descriptor enumerates integer-index keys in the wrong order.
func TestJsonStringifyOracleCatchesKeyOrder(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "mutant.ts")
	source := `console.log(JSON.stringify({ '2': 2, '1': 1, z: 'built'.repeat(2), a: 3 }) ?? 'missing');`
	if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	line, isWriteLine := program.Main[0].(ir.WriteLine)
	if !isWriteLine {
		test.Fatalf("want main to print first, got %#v", program.Main[0])
	}
	coalesce, isCoalesce := line.Value.(ir.Coalesce)
	if !isCoalesce {
		test.Fatalf("want the printed value to coalesce, got %#v", line.Value)
	}
	call, isStringify := coalesce.Value.(ir.JsonStringify)
	if !isStringify {
		test.Fatalf("want JSON.stringify coalesced, got %#v", coalesce.Value)
	}
	call.Schema.Fields[0], call.Schema.Fields[1] = call.Schema.Fields[1], call.Schema.Fields[0]
	native, binary := natively(test, program)
	if native.exitCode != 0 || len(native.stderr) != 0 {
		test.Fatalf("mutant must finish cleanly: exit %d stderr %q", native.exitCode, native.stderr)
	}
	if report := leaks(test, program, binary); report != "" {
		test.Fatalf("mutant must not be caught by the leak check: %s", report)
	}
	if difference := disagreement(onNode(test, path), native); difference != "stdout differs" {
		test.Fatalf("want Node alone to catch key order as stdout differs, got %q", difference)
	}
	test.Log("key-order mutant compiled, exited 0, leaked nothing, and Node caught stdout differs")
}
