package lower

import (
	"errors"
	"strings"
	"testing"
)

// unbrandTypes is tsc's phantom brands over Node, as the adapted tree declares them: Expression and its chain
// (LeftHandSideExpression extends UpdateExpression extends Expression) add nothing but an undefined brand, so
// phantomExtension names each; Declaration declares symbol beside its brand, so it's a real interface.
const unbrandTypes = "enum SyntaxKind { Identifier = 80, StringLiteral = 11, Block = 241 } " +
	"interface Node { readonly kind: SyntaxKind; readonly pos: number } " +
	"interface Expression extends Node { _expressionBrand: undefined } " +
	"interface UpdateExpression extends Expression { _updateExpressionBrand: undefined } " +
	"interface LeftHandSideExpression extends UpdateExpression { _leftHandSideExpressionBrand: undefined } " +
	"interface Declaration extends Node { _declarationBrand: undefined; readonly symbol: number } " +
	"interface Identifier extends LeftHandSideExpression, Declaration { readonly kind: SyntaxKind.Identifier; " +
	"readonly text: string } " +
	"interface StringLiteral extends LeftHandSideExpression { readonly kind: SyntaxKind.StringLiteral; readonly text: string } "

// A cast whose source holds a phantom member is judged on that member's base (unbrandedCastSource, #eg3krrp's
// unbranding ruled by Compiler, engine 1's first shape on #db79g62). tsc's own shapes lower: `Declaration | Expression`
// as Identifier (utilitiesPublic.ts:976) through the untagged arm over Declaration | Node, `Expression | undefined` as
// StringLiteral (utilities.ts:3786) through the absent road, and a chain three brands deep beside undefined. A cast
// that only removes undefined keeps its brand and its presence check (generators.ts's shape), and a value read after
// the cast is still the target's, brand included. Mutants: unbrandedCastSource answering source unchanged reds the
// three tsc shapes; its assignable test dropped reds "a cast that only removes undefined"; its chain cut to one step
// reds "a brand chain three deep".
func TestUnbrandedCastSourceLowers(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{"Declaration | Expression as Identifier", unbrandTypes +
			"function f(x: Declaration | Expression): string { return (x as Identifier).text; } const i: Identifier = { kind: SyntaxKind.Identifier, pos: 0, text: 't', symbol: 1, _expressionBrand: undefined, _updateExpressionBrand: undefined, _leftHandSideExpressionBrand: undefined, _declarationBrand: undefined }; console.log(f(i));"},
		{"Expression | undefined as StringLiteral", unbrandTypes +
			"function f(x: Expression | undefined): string { return (x as StringLiteral).text; } const s: StringLiteral = { kind: SyntaxKind.StringLiteral, pos: 0, text: 's', _expressionBrand: undefined, _updateExpressionBrand: undefined, _leftHandSideExpressionBrand: undefined }; console.log(f(s));"},
		{"a brand chain three deep", unbrandTypes +
			"function f(x: LeftHandSideExpression | undefined): string { return (x as StringLiteral).text; } const s: StringLiteral = { kind: SyntaxKind.StringLiteral, pos: 0, text: 's', _expressionBrand: undefined, _updateExpressionBrand: undefined, _leftHandSideExpressionBrand: undefined }; console.log(f(s));"},
		{"a cast that only removes undefined", unbrandTypes +
			"function f(x: Expression | undefined): number { return (x as Expression).pos; } const s: StringLiteral = { kind: SyntaxKind.StringLiteral, pos: 3, text: 's', _expressionBrand: undefined, _updateExpressionBrand: undefined, _leftHandSideExpressionBrand: undefined }; console.log(String(f(s)));"},
		{"a read after the cast keeps the target's brand", unbrandTypes +
			"function f(x: Expression | undefined): Expression { const s: StringLiteral = x as StringLiteral; const e: Expression = s; return e; } const s: StringLiteral = { kind: SyntaxKind.StringLiteral, pos: 0, text: 's', _expressionBrand: undefined, _updateExpressionBrand: undefined, _leftHandSideExpressionBrand: undefined }; console.log(String(f(s).pos));"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			if _, lowerSourceAsError := lowerSourceAs(test, probe.source, ".ts"); lowerSourceAsError != nil {
				test.Fatal(lowerSourceAsError)
			}
		})
	}
}

// What unbranding leaves as written (Compiler's conditions on #eg3krrp): the target's brand, so a cast to Expression
// is judged against Expression; the cast's words, which name the source as the program spelled it; and a member that
// isn't a phantom, Declaration, which keeps its stop where the untagged arm can't take it. A row with no words holds
// only that the cast stays stopped.
func TestUnbrandedCastSourceKeepsWhatsWritten(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, want, notWant string }{
		{
			"the words name the source as written",
			unbrandTypes + "function f(x: Expression | string): Identifier { return x as Identifier; }",
			"Expression",
			"Node",
		},
		{
			"in .a the downcast stays refused",
			unbrandTypes + "function f(x: Expression | undefined): StringLiteral { return x as StringLiteral; }",
			"",
			"",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			extension := ".ts"
			if strings.HasPrefix(probe.name, "in .a") {
				extension = ".a"
			}
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, extension)
			var refused *Refused
			var notYet *NotYet
			switch {
			case lowerSourceAsError == nil:
				test.Fatal("lowered: this cast must stay stopped")
			case !errors.As(lowerSourceAsError, &refused) && !errors.As(lowerSourceAsError, &notYet):
				test.Fatalf("want a stop, got %v", lowerSourceAsError)
			case probe.want != "" && !strings.Contains(lowerSourceAsError.Error(), probe.want):
				test.Fatalf("want words holding %q, got %v", probe.want, lowerSourceAsError)
			case probe.notWant != "" && strings.Contains(lowerSourceAsError.Error(), probe.notWant):
				test.Fatalf("words name the unbranded source %q: %v", probe.notWant, lowerSourceAsError)
			}
		})
	}
}
