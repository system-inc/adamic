package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
)

// #dsfzs4y, Adamic's ruling (Adamic.md#library.void-unobservable applied): an assignment whose value lands only in a
// written void result has no reader, so it's judged as a plain assignment. The rows are three of family 34's four
// tsc shapes, builder.ts's forEach accumulation and releaseProgram field and tsbuildPublic.ts's reporter
// property, with a block body's return and a parenthesized body beside them; program.ts's element write,
// the fourth, is TestAssignmentIntoWrittenVoidResultElementWriteMovesOn's.
// Each lowers and agrees with Node, on JavaScript and natively. A reader function reads each handle, so
// tsc doesn't narrow it to its initial undefined past the callback.
func TestAssignmentIntoWrittenVoidResultLowers(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, stdout string }{
		{
			"forEach accumulates",
			"function addRange(to: number[] | undefined, value: number): number[] {\n\tif (to === undefined) return [value];\n\tto.push(value);\n\treturn to;\n}\nlet diagnostics: number[] | undefined;\n[1, 2, 3].forEach(value => diagnostics = addRange(diagnostics, value));\nfunction count(): number { return diagnostics === undefined ? 0 : diagnostics.length; }\nconsole.log(String(count()));\n",
			"3\n",
		},
		{
			"object field",
			"interface Program { name: string }\ninterface State { program: Program | undefined }\ninterface Releaser { release(): void }\nconst state: State = { program: { name: 'p' } };\nconst releaser: Releaser = { release: () => state.program = undefined };\nreleaser.release();\nconsole.log(String(state.program === undefined));\n",
			"true\n",
		},
		{
			"reporter property",
			"interface Diagnostic { text: string }\ntype DiagnosticReporter = (diagnostic: Diagnostic) => void;\ninterface Host { onDiagnostic: DiagnosticReporter }\nconst host: Host = { onDiagnostic: (diagnostic: Diagnostic): void => { console.log(diagnostic.text); } };\nlet held: Diagnostic | undefined;\nhost.onDiagnostic = diagnostic => held = diagnostic;\nhost.onDiagnostic({ text: 'unrecoverable' });\nfunction heldText(): string { return held === undefined ? 'none' : held.text; }\nconsole.log(heldText());\n",
			"unrecoverable\n",
		},
		{
			"block body return",
			"let last: number[] | undefined;\n[4, 5].forEach(value => { return last = [value]; });\nfunction lastValue(): number { return last === undefined ? 0 : last[0] ?? 0; }\nconsole.log(String(lastValue()));\n",
			"5\n",
		},
		{
			"parenthesized body",
			"let last: number[] | undefined;\n[6, 7].forEach(value => (last = [value]));\nfunction lastValue(): number { return last === undefined ? 0 : last[0] ?? 0; }\nconsole.log(String(lastValue()));\n",
			"7\n",
		},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(probe.name+extension, func(test *testing.T) {
				test.Parallel()
				program := lowersAndAgreesWithNodeAs(test, probe.source, extension)
				if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != probe.stdout {
					test.Fatalf(
						"native: exit %d, stdout %q, stderr %q; want 0 and %q",
						code,
						stdout,
						stderr,
						probe.stdout,
					)
				}
			})
		}
	}
}

// program.ts's element write, resolutions.forEach((resolution, index) => result[...] = resolution),
// passes this rule and stops at the next one, an assignment's value read from an element store, which
// isn't lowered in any position yet. Its judgment here is asked directly and answers nil.
func TestAssignmentIntoWrittenVoidResultElementWriteMovesOn(test *testing.T) {
	test.Parallel()
	const source = "interface Resolution { file: string }\nconst result: Resolution[] = [{ file: 'a' }, { file: 'b' }];\nconst indices: number[] = [1, 0];\nconst resolutions: Resolution[] = [{ file: 'x' }, { file: 'y' }];\nresolutions.forEach((resolution, index) => result[indices[index] ?? 0] = resolution);\nconsole.log(String(result[0]?.file) + String(result[1]?.file));\n"
	for _, extension := range []string{".a", ".ts"} {
		_, lowerSourceAsError := lowerSourceAs(test, source, extension)
		var notYet *NotYet
		if !errors.As(lowerSourceAsError, &notYet) ||
			!strings.HasPrefix(notYet.What, "an assignment value to a member") {
			test.Fatalf(
				"%s: got %v, want the NotYet starting %q",
				extension,
				lowerSourceAsError,
				"an assignment value to a member",
			)
		}
	}
	finder, _ := cycleIndexTypes(test, source)
	judged := 0
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindBinaryExpression &&
			node.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken &&
			ast.IsElementAccessExpression(ast.SkipParentheses(node.AsBinaryExpression().Left)) {
			judged++
			if refuseOptionalWideningError := finder.lowering.refuseOptionalWidening(
				node,
			); refuseOptionalWideningError != nil {
				test.Fatalf("the element write's own judgment: got %v, want nil", refuseOptionalWideningError)
			}
		}
		return node.ForEachChild(visit)
	}
	finder.lowering.program.Files()[0].AsNode().ForEachChild(visit)
	if judged != 1 {
		test.Fatalf("judged %d element writes, want 1", judged)
	}
}

// #7n03qzg's witness, which tsc accepts and where Node throws (p.Low is a string), still stops.
func TestAssignmentIntoVoidResultKeepsTheWitness(test *testing.T) {
	test.Parallel()
	const source = `let x: { Low?: string } = {}; const p: Partial<{ Low: number }> = (x = {}); x.Low = "s"; console.log(String(p.Low?.toFixed()));`
	for _, extension := range []string{".a", ".ts"} {
		_, lowerSourceAsError := lowerSourceAs(test, source, extension)
		var refused *Refused
		var notYet *NotYet
		if !errors.As(lowerSourceAsError, &refused) && !errors.As(lowerSourceAsError, &notYet) {
			test.Fatalf("%s: want it stopped, got %v", extension, lowerSourceAsError)
		}
	}
}

const assignmentIntoVoidJudged = "an assignment used as a value whose target write type "

// Every road the ruling leaves out keeps #7n03qzg's judgment: a type parameter instantiated at void, which
// hands the value back; a value that can be a promise or a thenable (Adamic.md#concurrency.hidden-promise); a callback
// whose declared return is a union holding void; and a chain, whose inner value the outer target reads first. Each
// whole program stops, by this rule or an earlier one (a promise is refusePromiseIntoVoid's first), and this rule's own
// judgment of the assignment to held is asked directly, so an earlier rule can't hide a mutant.
// Mutants: the written-void test dropped (assignmentIntoWrittenVoid true past the slot's one signature)
// reds the generic row; the promise test dropped reds the promise and thenable rows.
func TestAssignmentIntoVoidResultKeepsItsJudgment(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{
			"generic at void",
			"function run<T>(callback: () => T): T { return callback(); }\nlet held: number[] | undefined;\nrun<void>(() => held = [1]);\nfunction count(): number { return held === undefined ? 0 : held.length; }\nconsole.log(String(count()));\n",
		},
		{
			"promise",
			"const make = (): Promise<number> => Promise.resolve(1);\nlet held: Promise<number> | undefined;\n[1].forEach(() => held = make());\nconsole.log(String(held === undefined));\n",
		},
		{
			"thenable",
			"interface Thenable { then(onDone: (value: number) => void): void }\nconst make = (): Thenable => ({ then: (onDone: (value: number) => void): void => { onDone(1); } });\nlet held: Thenable | undefined;\n[1].forEach(() => held = make());\nconsole.log(String(held === undefined));\n",
		},
		{
			"union with void",
			"function each(values: number[], callback: (value: number) => void | number[]): void { for (const value of values) callback(value); }\nlet held: number[] | string = '';\neach([1], value => held = [value]);\nfunction count(): number { return typeof held === 'string' ? 0 : held.length; }\nconsole.log(String(count()));\n",
		},
		{
			"chain",
			"let other: number[] | undefined;\nlet held: number[] | undefined;\n[1].forEach(value => held = other = [value]);\nfunction count(): number { return held === undefined ? 0 : held.length; }\nconsole.log(String(count()));\n",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			for _, extension := range []string{".a", ".ts"} {
				_, lowerSourceAsError := lowerSourceAs(test, probe.source, extension)
				var refused *Refused
				var notYet *NotYet
				if !errors.As(lowerSourceAsError, &refused) && !errors.As(lowerSourceAsError, &notYet) {
					test.Fatalf("%s: want it stopped, got %v", extension, lowerSourceAsError)
				}
				test.Logf("%s stops: %v", probe.name+extension, lowerSourceAsError)
			}
			finder, _ := cycleIndexTypes(test, probe.source)
			judged := 0
			var visit ast.Visitor
			visit = func(node *ast.Node) bool {
				if node.Kind == ast.KindBinaryExpression &&
					node.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken {
					if left := ast.SkipParentheses(
						node.AsBinaryExpression().Left,
					); ast.IsIdentifier(left) && left.Text() == "held" {
						judged++
						refuseOptionalWideningError := finder.lowering.refuseOptionalWidening(node)
						var later *NotYet
						if !errors.As(refuseOptionalWideningError, &later) ||
							!strings.HasPrefix(later.What, assignmentIntoVoidJudged) {
							test.Fatalf(
								"got %v, want the NotYet starting %q",
								refuseOptionalWideningError,
								assignmentIntoVoidJudged,
							)
						}
					}
				}
				return node.ForEachChild(visit)
			}
			finder.lowering.program.Files()[0].AsNode().ForEachChild(visit)
			if judged != 1 {
				test.Fatalf("judged %d assignments to held, want 1", judged)
			}
		})
	}
}
