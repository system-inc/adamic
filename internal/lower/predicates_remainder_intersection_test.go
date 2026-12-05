package lower

import (
	"embed"
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"strings"
	"testing"
)

//go:embed testdata/ruling12b/*.ts
var ruling12BPrograms embed.FS

func ruling12BSource(test *testing.T, name string) string {
	test.Helper()
	content, readFileError := ruling12BPrograms.ReadFile("testdata/ruling12b/" + name + ".ts")
	if readFileError != nil {
		test.Fatal(readFileError)
	}
	return string(content)
}

func TestClosedIntersectionRemainderAgreesWithNode(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct{ name, stdout string }{
		{"b1", "name\nliteral\n"},
		{"b-three-parts", "name\nliteral2\n"},
		{"b-two-plain", "name\nliteral\nother\n"},
		{"b-tagless-part", "name\nliteral\n"},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			program := lowersAndAgreesWithNodeAs(test, ruling12BSource(test, testCase.name), ".ts")
			if code, stdout, stderr := brandedNative(
				test,
				program,
			); code != 0 || stdout != testCase.stdout || stderr != "" {
				test.Fatalf(
					"native: exit %d, stdout %q, stderr %q; want exit 0 and %q",
					code,
					stdout,
					stderr,
					testCase.stdout,
				)
			}
		})
	}
}

func TestClosedIntersectionRemainderWrongFalseStops(test *testing.T) {
	test.Parallel()
	overloadCheckStops(test, ruling12BSource(test, "b4"), "", "predicate isPropertyAccess", "false branch")
}

func TestClosedIntersectionRemainderRefusesAccessorPart(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, ruling12BSource(test, "b2"), ".ts")
	if lowerSourceAsError == nil ||
		!strings.Contains(lowerSourceAsError.Error(), "checked predicate membership over an open tag domain") {
		test.Fatalf("want the open tag domain refusal, got %v", lowerSourceAsError)
	}
}

func TestClosedIntersectionRemainderRefusesClassPart(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, ruling12BSource(test, "b3"), ".ts")
	if lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), "a class instance") {
		test.Fatalf("want the class representation refusal, got %v", lowerSourceAsError)
	}

	// That refusal precedes predicate lowering. Pin the member test directly as well.
	lowering, types, _ := intersectionViewTypes(test)
	if lowering.checkedPredicateRemainderField(types["Nominal"]) {
		test.Fatal("the remainder member test must refuse the class-instance part")
	}
}

// Ruling 12 B checks each part's declaration. The pinned checker collects
// available declarations on the merged kind, so b2's accessor is visible
// there too. A mapped kind with no declaration of its own separates the checks.
func TestClosedIntersectionRemainderRefusesUndeclaredPart(test *testing.T) {
	test.Parallel()
	lowering, types, _ := intersectionViewTypes(test)
	member := types["MappedKind"]
	if member == nil || !lowering.plainObjectIntersection(member) {
		test.Fatal("MappedKind must be a plain object intersection")
	}
	merged := lowering.checker.GetPropertyOfType(member, "kind")
	if merged == nil || len(merged.Declarations()) == 0 {
		test.Fatal("the merged kind must have a declaration")
	}
	for _, declaration := range merged.Declarations() {
		if declaration.Kind != ast.KindPropertySignature && declaration.Kind != ast.KindPropertyDeclaration {
			test.Fatalf("the merged kind must have only field declarations, got %v", declaration.Kind)
		}
	}

	missing := ""
	for _, part := range member.Types() {
		if property := lowering.checker.GetPropertyOfType(
			part,
			"kind",
		); property != nil && len(property.Declarations()) == 0 {
			missing = lowering.checker.TypeToString(part)
			break
		}
	}
	if missing == "" {
		test.Fatal("a part must have a kind with no declaration")
	}
	if lowering.checkedPredicateRemainderField(member) {
		test.Fatalf("admitted %s, whose kind has no declaration", missing)
	}

	_, lowerSourceAsError := lowerSourceAs(test, ruling12BSource(test, "b-mapped-kind"), ".ts")
	if lowerSourceAsError == nil ||
		!strings.Contains(lowerSourceAsError.Error(), "checked predicate membership over an open tag domain") {
		test.Fatalf("want the open tag domain refusal, got %v", lowerSourceAsError)
	}
}

// Ruling 12 B accepts plain intersection members in a closed remainder.
// Main's ruling 12 A never road takes only plain members, so an intersection
// that passes the per-part field check must still keep main's refusal there.
func TestClosedIntersectionNeverRemainderKeepsMainsRefusal(test *testing.T) {
	test.Parallel()
	source := ruling12BSource(test, "b-empty")
	withAccessChecker(test, source, func(lowering *lowering, statements []*ast.Node) {
		read := namedStatement(statements, ast.KindFunctionDeclaration, "read")
		if read == nil {
			test.Fatal("missing read function")
		}
		var call *ast.CallExpression
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if ast.IsCallExpression(node) && sourceExpression(node) == "isLiteralAccess(expr)" {
				call = node.AsCallExpression()
				return true
			}
			return node.ForEachChild(visit)
		}
		read.ForEachChild(visit)
		if call == nil {
			test.Fatal("missing isLiteralAccess(expr) call")
		}
		argument := call.Arguments.Nodes[0]
		incoming := lowering.checker.GetTypeAtLocation(argument)
		if incoming.Flags()&checker.TypeFlagsIntersection == 0 || !lowering.checkedPredicateRemainderField(incoming) {
			test.Fatalf(
				"want an intersection that passes the per-part field check, got %s",
				lowering.checker.TypeToString(incoming),
			)
		}
		if tag := lowering.fieldLiteral(incoming, "kind"); tag == nil || lowering.tagHoldsAnyNumber(tag) {
			test.Fatal("want a closed literal kind on LiteralAccess")
		}
		flow := &ast.FlowNode{
			Flags:      ast.FlowFlagsFalseCondition,
			Node:       call.AsNode(),
			Antecedent: &ast.FlowNode{Flags: ast.FlowFlagsStart},
		}
		remainder := lowering.concrete(predicateFlowType(lowering.checker, argument, incoming, incoming, nil, flow))
		if remainder.Flags()&checker.TypeFlagsNever == 0 {
			test.Fatalf("want a never false remainder, got %s", lowering.checker.TypeToString(remainder))
		}
		if got := lowering.checkedPredicateClosedRemainder(call, 0); got != nil {
			test.Errorf(
				"the empty-remainder intersection guard must refuse LiteralAccess, got %s",
				lowering.checker.TypeToString(got),
			)
		}
	})

	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	if lowerSourceAsError == nil ||
		!strings.Contains(lowerSourceAsError.Error(), "checked predicate membership over an open tag domain") {
		test.Fatalf("want the open tag domain refusal, got %v", lowerSourceAsError)
	}
}
