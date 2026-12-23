package oracle

import (
	"os"
	"path/filepath"
	"testing"
)

// jsonUndefinedBooleanCopy is a copy of an object that holds v as a boolean, given undefined through a wider type.
const jsonUndefinedBooleanCopy = `const one: { readonly v: boolean; readonly w: string } = { v: true, w: 'w' };
const c: { v?: boolean | undefined; w: string } = { ...one };
c.v = undefined;
`

// jsonUndefinedBooleans are programs that write undefined where an object holds a boolean, and give it to JSON.
var jsonUndefinedBooleans = []struct{ name, source string }{
	{"object", jsonUndefinedBooleanCopy + `console.log(JSON.stringify(c) ?? 'nothing');
`},
	{"nested", jsonUndefinedBooleanCopy + `console.log(JSON.stringify({ inside: c }) ?? 'nothing');
`},
	{"in a list", jsonUndefinedBooleanCopy + `console.log(JSON.stringify([c, c]) ?? 'nothing');
`},
	{"indented", jsonUndefinedBooleanCopy + `console.log(JSON.stringify(c, null, 2) ?? 'nothing');
`},
	{"a class instance's copy", `class Flag { v: boolean = true; w = 'w'; }
const c: { v?: boolean | undefined; w: string } = { ...new Flag() };
c.v = undefined;
console.log(JSON.stringify(c) ?? 'nothing');
`},
	{"both booleans stay", `const one: { readonly v: boolean; readonly w: boolean } = { v: true, w: false };
const c: { v?: boolean | undefined; w?: boolean | undefined } = { ...one };
c.v = false;
c.w = true;
console.log(JSON.stringify(c) ?? 'nothing');
`},
}

// A copy keeps the shape it was made with, so a slot JSON describes as a boolean can hold undefined, and
// JSON.stringify leaves that field out as Node does (#c667tnx). Each program runs as .ts and as .a, released,
// sanitized and through JavaScript. go/tests/oracle/json-undefined-boolean.mutants.md has the mutant.
func TestJsonLeavesOutABooleanSetToUndefined(test *testing.T) {
	test.Parallel()
	for _, pin := range jsonUndefinedBooleans {
		for _, extension := range []string{".ts", ".a"} {
			test.Run(pin.name+extension, func(test *testing.T) {
				test.Parallel()
				path := filepath.Join(test.TempDir(), "main"+extension)
				if writeError := os.WriteFile(path, []byte(pin.source), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
				truth := onNode(test, path)
				if truth.exitCode != 0 || len(truth.stdout) == 0 || len(truth.stderr) != 0 {
					test.Fatalf(
						"source on Node: exit %d stdout %q stderr %q",
						truth.exitCode,
						truth.stdout,
						truth.stderr,
					)
				}
				program, loweredError := lowered(test, path)
				if loweredError != nil {
					test.Fatalf("Lower: %v", loweredError)
				}
				sanitized, _ := natively(test, program)
				for _, backend := range []struct {
					name string
					got  run
				}{
					{"release", released(test, program)},
					{"sanitized", sanitized},
					{"JavaScript", onJavaScriptBackend(test, program)},
				} {
					if difference := disagreement(truth, backend.got); difference != "" {
						test.Errorf(
							"%s: %s: Node %q, got exit %d stdout %q stderr %q",
							backend.name,
							difference,
							truth.stdout,
							backend.got.exitCode,
							backend.got.stdout,
							backend.got.stderr,
						)
					}
				}
			})
		}
	}
}
