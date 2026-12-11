package lower

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

type enumerationReachMutation struct {
	name, before, after, pin string
	rows                     []string
}

var enumerationReachMutations = []enumerationReachMutation{
	{
		"WholeGraph",
		"if reach.unknown {",
		"if true || reach.unknown {",
		"TestEnumerationReachUnrelatedGetterLowers",
		[]string{"unrelated was refused"},
	},
	{
		"UnionMembers",
		"case flags&checker.TypeFlagsUnion != 0:",
		"case false && flags&checker.TypeFlagsUnion != 0:",
		"TestEnumerationReachUnionLowers",
		[]string{"union was refused"},
	},
	{
		"DeepReach",
		"if !deep {",
		"if true {",
		"TestEnumerationReachDeepGetterRefused/(field|element)",
		[]string{"field was admitted", "element was admitted"},
	},
	{
		"DiscriminatedUnion",
		"types = append(types, next.proven) // the union itself",
		"// the union itself is left unread",
		"TestEnumerationReachReachingGetterRefused/discriminated",
		[]string{"discriminated was admitted"},
	},
	{
		"GenericLiteral",
		"	if holder == nil {\n		return nil, false\n	}\n	if holder.Kind == ast.KindObjectLiteralExpression {",
		"	if holder == nil || enumerationGenericContext(holder) {\n		return nil, false\n	}\n	if holder.Kind == ast.KindObjectLiteralExpression {",
		"TestEnumerationReachGenericLiteralLowers",
		[]string{"generic literal was refused"},
	},
	{
		"LiteralTypeParameter",
		"\t\tif lowering.eachReached(owner, 0,",
		"\t\tif false && lowering.eachReached(owner, 0,",
		"TestEnumerationReachReachingGetterRefused/held",
		[]string{"held was admitted"},
	},
	{
		"DeclaredOwner",
		"\t\tif declared, named := lowering.enumerationLiteralDeclaredOwner(holder); named {",
		"\t\tif declared, named := lowering.enumerationLiteralDeclaredOwner(holder); false && named {",
		"TestEnumerationReachDeclaredLiteralLowers",
		[]string{"declared literal was refused"},
	},
	{
		"GenericClass",
		"		if enumerationGenericContext(class.Parent) {",
		"		if enumerationGenericContext(class) {",
		"TestEnumerationReachGenericClassLowers",
		[]string{"generic class was refused"},
	},
	{
		"AnyInstance",
		"\t\towners = append(owners, lowering.enumerationAnyInstance(side, static))",
		"		owners = append(owners, side)",
		"TestEnumerationReachReachingGetterRefused/generic",
		[]string{"generic was admitted"},
	},
	{
		"Contextual",
		"\t\tif contextual := lowering.enumerationLiteralContextualOwners(holder); contextual != nil {",
		"\t\tif contextual := lowering.enumerationLiteralContextualOwners(holder); false && contextual != nil {",
		"TestEnumerationReachContextualLiteralLowers",
		[]string{"contextual literal was refused"},
	},
	{
		"ContextualScope",
		"\tif len(enclosing) != 0 &&\n\t\tlowering.eachReached(contextual,",
		"\tif false && len(enclosing) != 0 && lowering.eachReached(contextual,",
		"TestEnumerationReachReachingGetterRefused/held",
		[]string{"held was admitted"},
	},
	{
		"OneWay",
		"lowering.checker.IsTypeAssignableTo(owner, read) || lowering.checker.IsTypeAssignableTo(read, owner)",
		"lowering.checker.IsTypeAssignableTo(owner, read)",
		"TestEnumerationReachDowncastRefused",
		[]string{"downcast was admitted"},
	},
	{
		"ViewPass",
		"func (lowering *lowering) checkEnumerationReachViews() error {",
		"func (lowering *lowering) checkEnumerationReachViews() error {\n\treturn nil // mutant: no admitted enumeration is held against the checked views",
		"TestEnumerationReachViewRefused/sibling",
		[]string{"sibling was admitted"},
	},
}

func enumerationReachMutantBinary(test *testing.T, mutation enumerationReachMutation) string {
	test.Helper()
	return build_cache.GoTestMutated(
		test,
		"",
		"enumeration-reach-"+mutation.name+".test",
		"./go/compiler/lower",
		nil,
		[]build_cache.Mutation{
			{
				File:   "go/compiler/lower/lowering_enumeration_accessor_reach.go",
				Before: mutation.before,
				After:  mutation.after,
			},
		},
	)
}
func TestProduct_EnumerationReachWholeGraphMutant(test *testing.T) {
	test.Parallel()
	enumerationReachMutantBinary(test, enumerationReachMutations[0])
}
func TestProduct_EnumerationReachUnionMembersMutant(test *testing.T) {
	test.Parallel()
	enumerationReachMutantBinary(test, enumerationReachMutations[1])
}
func TestProduct_EnumerationReachDeepReachMutant(test *testing.T) {
	test.Parallel()
	enumerationReachMutantBinary(test, enumerationReachMutations[2])
}

func TestProduct_EnumerationReachDiscriminatedUnionMutant(test *testing.T) {
	test.Parallel()
	enumerationReachMutantBinary(test, enumerationReachMutations[3])
}

func TestProduct_EnumerationReachGenericLiteralMutant(test *testing.T) {
	test.Parallel()
	enumerationReachMutantBinary(test, enumerationReachMutations[4])
}

func TestProduct_EnumerationReachLiteralTypeParameterMutant(test *testing.T) {
	test.Parallel()
	enumerationReachMutantBinary(test, enumerationReachMutations[5])
}

func TestProduct_EnumerationReachDeclaredOwnerMutant(test *testing.T) {
	test.Parallel()
	enumerationReachMutantBinary(test, enumerationReachMutations[6])
}

func TestProduct_EnumerationReachGenericClassMutant(test *testing.T) {
	test.Parallel()
	enumerationReachMutantBinary(test, enumerationReachMutations[7])
}

func TestProduct_EnumerationReachAnyInstanceMutant(test *testing.T) {
	test.Parallel()
	enumerationReachMutantBinary(test, enumerationReachMutations[8])
}

func TestProduct_EnumerationReachContextualMutant(test *testing.T) {
	test.Parallel()
	enumerationReachMutantBinary(test, enumerationReachMutations[9])
}

func TestProduct_EnumerationReachContextualScopeMutant(test *testing.T) {
	test.Parallel()
	enumerationReachMutantBinary(test, enumerationReachMutations[10])
}

func TestProduct_EnumerationReachOneWayMutant(test *testing.T) {
	test.Parallel()
	enumerationReachMutantBinary(test, enumerationReachMutations[11])
}

func TestProduct_EnumerationReachViewPassMutant(test *testing.T) {
	test.Parallel()
	enumerationReachMutantBinary(test, enumerationReachMutations[12])
}

// The mutants run one at a time, so at most one mutant binary competes with this package's own tests on a
// small box. Each pin fails fast under its mutant, so the walk stays far inside the test budget.
func TestEnumerationReachMutantsAreCaught(test *testing.T) {
	test.Parallel()
	for _, enumerationReachMutation := range enumerationReachMutations {
		// Not parallel: the box's cores and memory, which each mutant binary shares with this package's own
		// tests, so the mutants run one at a time.
		test.Run(enumerationReachMutation.name, func(test *testing.T) {
			binary := enumerationReachMutantBinary(test, enumerationReachMutation)
			command := exec.CommandContext(
				test.Context(),
				binary,
				"-test.run",
				"^"+strings.ReplaceAll(enumerationReachMutation.pin, "/", "$/^")+"$",
				"-test.count=1",
				"-test.v",
			)
			stdout, stderr, captureError := child_guard.Capture(test.Context(), command)
			var exit *exec.ExitError
			if !errors.As(captureError, &exit) || exit.ExitCode() != 1 {
				test.Fatalf(
					"%s enumeration reach mutant missed %s: %v\n%s\n%s",
					enumerationReachMutation.name,
					enumerationReachMutation.pin,
					captureError,
					stdout,
					stderr,
				)
			}
			for _, row := range enumerationReachMutation.rows {
				if !strings.Contains(string(stdout), "enumeration reach row "+row) {
					test.Fatalf(
						"%s enumeration reach mutant missed %s:\n%s",
						enumerationReachMutation.name,
						row,
						stdout,
					)
				}
			}
			test.Logf(
				"%s enumeration reach mutant caught by %s:\n%s",
				enumerationReachMutation.name,
				enumerationReachMutation.pin,
				stdout,
			)
		})
	}
}
