package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A checked view over an intersection of plain object types (#qqvq6n7) is described by the
// intersection's resolved properties, each with its refined type: a boolean literal refinement, a
// base field, a field narrowed from string | number to string, an added field, a nested
// intersection read field by field, and a write through it that reads back. Each agrees with Node
// natively, sanitized and on the JavaScript backend. The nested ones cast through an interface that
// extends its source with no tag of its own, the downcast .a refuses (#995z2fa), so each is .ts.
func TestIntersectionViewsAgreeWithNode(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/intersection_views"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".ts") {
			continue
		}
		programs++
		path := directory + "/" + entry.Name()
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			loomViewsDAgrees(test, path)
		})
	}
	if programs != 3 {
		test.Fatalf(
			"%d programs in %s, want 3: a program added or removed needs this count changed with it",
			programs,
			directory,
		)
	}
}

// Where the object doesn't hold what the intersection refines a field to, the read stops with the
// view's message and exit 70, after the untagged call has printed what Node prints: a literal tag
// that holds another number, a boolean refined to true that holds false, and a field narrowed to a
// string that holds a number. A write stops where the slot holds what the view says it can't.
// Node, without the checks, prints on.
func TestIntersectionViewsStopAtTheRead(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/intersection_views_stops/"
	for _, stop := range []struct{ name, node, stdout, stderr string }{
		{
			"nested_literal.ts",
			"other\nnode:fs 12\n",
			"other\n",
			"field read failed: imported.argument.literal expected 11, found number 12",
		},
		{
			"nested_boolean.ts",
			"other\n4 false\n",
			"other\n",
			"field read failed: declaration.clause.isTypeOnly expected true, found boolean false",
		},
		{
			"nested_token.ts",
			"other\nnode:fs undefined\n",
			"other\n",
			"field read failed: imported.argument.token is not a string; expected string, found number",
		},
		{
			"nested_write.ts",
			"other\nstamped\nnumber\n",
			"other\n",
			"field read failed: <write>.flags is not a number; expected number, found string",
		},
	} {
		test.Run(stop.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, directory+stop.name))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			if truth := onNode(test, path); truth.exitCode != 0 || string(truth.stdout) != stop.node {
				test.Fatalf("Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			want := run{
				exitCode: 70,
				stdout:   []byte(stop.stdout),
				stderr:   []byte("adamic: panic: " + stop.stderr + "\n"),
			}
			sanitized, _ := nativelyUncached(test, program)
			for backend, got := range map[string]run{
				"native":     releasedUncached(test, program),
				"sanitized":  sanitized,
				"javascript": onJavaScriptBackend(test, program),
			} {
				if diff := disagreement(want, got); diff != "" {
					test.Errorf("%s: %s, stderr %q", backend, diff, got.stderr)
				}
			}
		})
	}
}

// The four stops are negative witnesses of the checked_boundary form (#qqvq6n7), listed in
// go/tests/admission/negative-witnesses.json, and each one's repair, which stores what the view
// says the field holds, agrees with Node natively, sanitized and on JavaScript.
func TestIntersectionViewWitnessRepairsAgreeWithNode(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"nested_literal", "nested_boolean", "nested_token", "nested_write"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			loomViewsDAgrees(test, "go/tests/oracle/testdata/intersection_views_stops/"+name+"_repaired.ts")
		})
	}
}

// A checked view over an intersection admits a value the way a view over an interface does, so every road by
// which a view's value is seen as another type and read (#80cs7rz) must stop the same way when the value is an
// intersection's (Compiler's gate on #qqvq6n7). The intersection is entered as nested.ts enters one, a field
// read out of an interface view: each cast road of view_widened_test.go is rewritten so Lit is
// Node & { readonly kind: 9; readonly text: string }, held in Outer's inner, and the cast n as Lit becomes
// (n as Outer).inner: the rewrite replaces Lit's declaration and the lying value, and moves only what follows
// the cast on its line. #80cs7rz held each NotYet at the read; #zpzm9ta checks it where it's made, so each
// lowers, and its lie stops at the same read with the same located failure as view_widened_test.go's on
// sanitized native, release native and JavaScript, where Node prints the field. Mutants: checkViewWidenedReads
// returning nil at once, or readiness stripping a marked read's view, and every one reads the lie raw;
// intersectionViewFamily always "intersection" (the contract this change builds dropped) stops each at another
// place, so the intersection's own contract is what these reach.
// Ruling: Adamic.md#casts.view-checked-everywhere.
func TestIntersectionViewWidenedReadIsChecked(test *testing.T) {
	test.Parallel()
	const declared = "interface Lit extends Node {\n    readonly kind: 9;\n    readonly text: string;\n}\n"
	const nested = "interface Outer extends Node {\n    readonly kind: 9;\n    readonly inner: Lit;\n}\n" +
		"type Lit = Node & { readonly kind: 9; readonly text: string };\n"
	const lying = "const v = { kind: 9, pos: 1, text: 5 };\n"
	const lyingInner = "const v = { kind: 9, pos: 1, inner: { kind: 9, pos: 1, text: 5 } };\n"
	const cast = "n as Lit"
	const nestedCast = "(n as Outer).inner"
	for _, probe := range []struct{ file, read, node string }{
		{"view_widened.ts", "h.text", "5\n"},
		{"view_widened_array.ts", "h.text", "5\n"},
		{"view_widened_map.ts", "h.text", "5\n"},
		{"view_widened_closure.ts", "h.text", "5\n"},
		{"view_widened_parameter.ts", "x.text", "5\n"},
		{"view_widened_return.ts", "h.text", "5\n"},
		{"view_widened_field.ts", "b.item.text", "5\n"},
		{"view_widened_destructure.ts", "text (field text)", "5\n"},
		{"view_widened_template.ts", "h.text", "t=5\n"},
		{"view_widened_conditional.ts", "h.text", "5\n"},
		{"view_widened_class_field.ts", "this.h.text", "5\n"},
		{"view_widened_satisfies.ts", "h2.text", "5\n"},
		{"view_widened_optional.ts", "h?.text", "5\n"},
		{"view_widened_anonymous.ts", "r.text", "5\n"},
	} {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			source, readError := os.ReadFile(
				filepath.Join(repository, "go/tests/oracle/testdata/reland_refused", probe.file),
			)
			if readError != nil {
				test.Fatal(readError)
			}
			if strings.Count(string(source), declared) != 1 || strings.Count(string(source), lying) != 1 {
				test.Fatalf("%s isn't the shape the rewrite expects: the rewrite would test nothing", probe.file)
			}
			rewritten := strings.Replace(strings.Replace(string(source), declared, nested, 1), lying, lyingInner, 1)
			lines := strings.Split(rewritten, "\n")
			casts := 0
			for index, text := range lines {
				if !strings.Contains(text, cast) {
					continue
				}
				casts += strings.Count(text, cast)
				lines[index] = strings.Replace(text, cast, nestedCast, 1)
			}
			if casts != 1 {
				test.Fatalf("%s has %d casts to Lit, want 1", probe.file, casts)
			}
			path := filepath.Join(test.TempDir(), probe.file)
			if writeError := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			if truth := onNode(test, path); disagreement(run{stdout: []byte(probe.node)}, truth) != "" {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("want the widened read lowered as a checked read, got %v", loweredError)
			}
			stopsAtFieldRead(
				test,
				program,
				"",
				"field read failed: "+probe.read+" is not a string; expected string, found number",
			)
		})
	}
}

// A cast from Node straight to Node & { ... } is an entry since engine 1's second shape (Adamic's ruling on #db79g62,
// amending the descriptor row; his Q3 on #b5w3ycg, Nov 22, held it NotYet because a check could decide it and none
// was built). It's castRoad's structural view of the checker's merged properties, which checks every field where it's
// read. A value with the kind and without the added field is a lie the cast's tag test doesn't see, and it stops at
// the read on every backend, where Node prints undefined, as the predicate entry below does.
func TestIntersectionDirectEntryChecksAtTheRead(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "cast.ts")
	source := "interface Node { readonly kind: number; readonly pos: number; }\ntype Lit = Node & { readonly kind: 9; readonly text: string; };\nfunction show(n: Node): void { if (n.kind === 9) { const l = n as Lit; console.log(l.text); } }\nshow({ kind: 9, pos: 1 });\n"
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if truth := onNode(test, path); disagreement(run{stdout: []byte("undefined\n")}, truth) != "" {
		test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatalf("want the cast lowered with its view, got %v", loweredError)
	}
	stopsAtFieldRead(test, program, "", "field read failed: l.text is not initialized; expected string, found missing")
}

// A checked predicate claiming an intersection with one literal kind is an entry (#c7w6j0y's compound-node
// cause): the call tests the tag, and the view over the intersection checks every field where it's read. A
// value with the kind and without the added field is a lie the predicate's body doesn't see, and it stops at
// the read on every backend, where Node prints undefined.
func TestIntersectionPredicateEntryChecksAtTheRead(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "predicate.ts")
	source := "interface Node { readonly kind: number; readonly pos: number; }\ntype Lit = Node & { readonly kind: 9; readonly text: string; };\nfunction isLit(n: Node): n is Lit { return n.kind === 9; }\nfunction show(n: Node): void { if (isLit(n)) { console.log(n.text); } }\nshow({ kind: 9, pos: 1 });\n"
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if truth := onNode(test, path); disagreement(run{stdout: []byte("undefined\n")}, truth) != "" {
		test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatalf("want the predicate lowered with its view, got %v", loweredError)
	}
	stopsAtFieldRead(test, program, "", "field read failed: n.text is not initialized; expected string, found missing")
}
