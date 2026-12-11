package lower

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

type kindSetMutation struct{ name, before, after, pin, witness string }

var kindSetMutations = []kindSetMutation{
	{
		"Disjunction",
		"return setBody.comparisons(expression.Left) && setBody.comparisons(expression.Right)",
		"return false",
		"TestKindSetBodyGrammar/disjunction",
		"kind-set grammar disjunction",
	},
	{
		"Switch",
		"return setBody.switchBody(statements[0], len(statements) == 2)",
		"return false",
		"TestKindSetBodyGrammar/switch",
		"kind-set grammar switch",
	},
	{
		"SwitchTail",
		"return hasDefault || tailFalse",
		"return hasDefault",
		"TestKindSetBodyGrammar/switch_tail",
		"kind-set grammar switch_tail",
	},
	{
		"Alias",
		"setBody.alias = setBody.lowering.checker.GetSymbolAtLocation(declaration.Name())",
		"setBody.alias = nil",
		"TestKindSetBodyGrammar/alias",
		"kind-set grammar alias",
	},
	{
		"Guard",
		"return setBody.guard(expression.Left) && setBody.comparisons(expression.Right)",
		"_ = expression; return false",
		"TestKindSetBodyGrammar/guard",
		"kind-set grammar guard",
	},
	{
		"DoubleGuard",
		"if tested.Kind == ast.KindPrefixUnaryExpression &&\n\t\ttested.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken {",
		"if false && tested.Kind == ast.KindPrefixUnaryExpression && tested.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken {",
		"TestKindSetBodyGrammar/double_guard",
		"kind-set grammar double_guard",
	},
	{
		"IfGuard",
		"return test.ElseStatement == nil &&\n\t\t\ttest.ThenStatement.Kind == ast.KindBlock &&\n\t\t\tsetBody.guard(test.Expression) &&\n\t\t\tsetBody.body(test.ThenStatement)",
		"_ = test; return false",
		"TestKindSetBodyGrammar/if_guard_alias",
		"kind-set grammar if_guard_alias",
	},
	{
		"FalseSide",
		"// Preserve the singleton rule exactly, including never (an empty K(S)).",
		"return lowering.kindSetMeets(tag, set) // mutant: drop any tag that meets the set",
		"TestKindSetFalseSideKeepsPartialTag",
		"kind-set partial tag was dropped from the false side",
	},
	{
		"FirstKindFit",
		"for _, kind := range call.members {",
		"for _, kind := range call.members[:1] {",
		"TestKindSetClosedSourcesFitEveryKind/one_does_not_fit",
		"kind-set all-kinds fit",
	},
	{
		"NotEqual",
		"if expression.OperatorToken.Kind != ast.KindEqualsEqualsEqualsToken {",
		"if expression.OperatorToken.Kind != ast.KindEqualsEqualsEqualsToken && expression.OperatorToken.Kind != ast.KindExclamationEqualsEqualsToken {",
		"TestKindSetPredicateFallbacksKeepFamilyOne/not_equal",
		"kind-set body fallback not_equal",
	},
	{
		"EnumIdentity",
		"if identity == nil || setBody.enum != nil && setBody.enum != identity {",
		"if identity == nil {",
		"TestKindSetPredicateFallbacksKeepFamilyOne/two_enums",
		"kind-set body fallback two_enums",
	},
	{
		"PrimitiveGuard",
		"if part.Flags()&checker.TypeFlagsPrimitive != 0 &&\n\t\t\tpart.Flags()&(checker.TypeFlagsNull|checker.TypeFlagsUndefined) == 0 {",
		"if false && part.Flags()&checker.TypeFlagsPrimitive != 0 && part.Flags()&(checker.TypeFlagsNull|checker.TypeFlagsUndefined) == 0 {",
		"TestKindSetPredicateFallbacksKeepFamilyOne/primitive_guard",
		"kind-set body fallback primitive_guard",
	},
	{
		"TrueDefault",
		"if falls || clause.Kind == ast.KindDefaultClause && outcome {\n\t\t\treturn false\n\t\t}\n\t\tif value != nil && outcome {",
		"if falls {\n\t\t\treturn false\n\t\t}\n\t\tif value != nil && outcome {",
		"TestKindSetPredicateFallbacksKeepFamilyOne/true_default",
		"kind-set body fallback true_default",
	},
	{
		"DuplicateCase",
		"if checker.CheckerIsTypeIdenticalTo(setBody.lowering.checker, earlier, value) {",
		"if false && checker.CheckerIsTypeIdenticalTo(setBody.lowering.checker, earlier, value) {",
		"TestKindSetPredicateFallbacksKeepFamilyOne/(duplicate_case|k04)",
		"kind-set body fallback duplicate_case",
	},
	{
		"UnionClaimFit",
		"if !walk.lowering.closedKindSourcesFit(member, call.field, kind, claimed) {",
		"if claimed.Flags()&checker.TypeFlagsUnion == 0 && !walk.lowering.closedKindSourcesFit(member, call.field, kind, claimed) {",
		"TestKindSetUnionClaimFitsEverySource/odd_.*",
		"kind-set union claim",
	},
}

func kindSetMutantBinary(test *testing.T, mutation kindSetMutation) string {
	test.Helper()
	file := "go/compiler/lower/kind_set_body.go"
	switch mutation.name {
	case "FalseSide":
		file = "go/compiler/lower/lowering.go"
	case "FirstKindFit", "UnionClaimFit":
		file = "go/compiler/lower/enum_tag_walk.go"
	}
	return build_cache.GoTestMutated(
		test,
		"",
		"kind-set-"+mutation.name+".test",
		"./go/compiler/lower",
		nil,
		[]build_cache.Mutation{{File: file, Before: mutation.before, After: mutation.after}},
	)
}
func TestProduct_KindSetDisjunctionMutant(test *testing.T) {
	test.Parallel()
	kindSetMutantBinary(test, kindSetMutations[0])
}
func TestProduct_KindSetSwitchMutant(test *testing.T) {
	test.Parallel()
	kindSetMutantBinary(test, kindSetMutations[1])
}
func TestProduct_KindSetSwitchTailMutant(test *testing.T) {
	test.Parallel()
	kindSetMutantBinary(test, kindSetMutations[2])
}
func TestProduct_KindSetAliasMutant(test *testing.T) {
	test.Parallel()
	kindSetMutantBinary(test, kindSetMutations[3])
}
func TestProduct_KindSetGuardMutant(test *testing.T) {
	test.Parallel()
	kindSetMutantBinary(test, kindSetMutations[4])
}
func TestProduct_KindSetDoubleGuardMutant(test *testing.T) {
	test.Parallel()
	kindSetMutantBinary(test, kindSetMutations[5])
}
func TestProduct_KindSetIfGuardMutant(test *testing.T) {
	test.Parallel()
	kindSetMutantBinary(test, kindSetMutations[6])
}
func TestProduct_KindSetFalseSideMutant(test *testing.T) {
	test.Parallel()
	kindSetMutantBinary(test, kindSetMutations[7])
}
func TestProduct_KindSetFirstKindFitMutant(test *testing.T) {
	test.Parallel()
	kindSetMutantBinary(test, kindSetMutations[8])
}
func TestProduct_KindSetNotEqualMutant(test *testing.T) {
	test.Parallel()
	kindSetMutantBinary(test, kindSetMutations[9])
}
func TestProduct_KindSetEnumIdentityMutant(test *testing.T) {
	test.Parallel()
	kindSetMutantBinary(test, kindSetMutations[10])
}
func TestProduct_KindSetPrimitiveGuardMutant(test *testing.T) {
	test.Parallel()
	kindSetMutantBinary(test, kindSetMutations[11])
}
func TestProduct_KindSetTrueDefaultMutant(test *testing.T) {
	test.Parallel()
	kindSetMutantBinary(test, kindSetMutations[12])
}
func TestProduct_KindSetDuplicateCaseMutant(test *testing.T) {
	test.Parallel()
	kindSetMutantBinary(test, kindSetMutations[13])
}
func TestProduct_KindSetUnionClaimFitMutant(test *testing.T) {
	test.Parallel()
	kindSetMutantBinary(test, kindSetMutations[14])
}
func TestKindSetBodyMutantsAreCaught(test *testing.T) {
	test.Parallel()
	for _, kindSetMutation := range kindSetMutations {
		test.Run(kindSetMutation.name, func(test *testing.T) {
			test.Parallel()
			binary := kindSetMutantBinary(test, kindSetMutation)
			command := exec.CommandContext(
				test.Context(),
				binary,
				"-test.run",
				"^"+strings.ReplaceAll(kindSetMutation.pin, "/", "$/^")+"$",
				"-test.count=1",
				"-test.v",
			)
			stdout, stderr, captureError := child_guard.Capture(test.Context(), command)
			var exit *exec.ExitError
			if !errors.As(captureError, &exit) ||
				exit.ExitCode() != 1 ||
				!strings.Contains(string(stdout), kindSetMutation.witness) {
				test.Fatalf(
					"%s mutant missed %s: %v\n%s\n%s",
					kindSetMutation.name,
					kindSetMutation.pin,
					captureError,
					stdout,
					stderr,
				)
			}
			if kindSetMutation.name == "DuplicateCase" &&
				!strings.Contains(string(stdout), "kind-set body fallback k04") {
				test.Fatalf("duplicate-case mutant missed the equal-value k04 row:\n%s", stdout)
			}
			if kindSetMutation.name == "UnionClaimFit" {
				for _, row := range []string{"odd_declared", "odd_built", "odd_anonymous"} {
					if !strings.Contains(string(stdout), "kind-set union claim "+row+":") {
						test.Fatalf("union-claim mutant missed %s:\n%s", row, stdout)
					}
				}
			}
			test.Logf("%s mutant caught by %s:\n%s", kindSetMutation.name, kindSetMutation.pin, stdout)
		})
	}
}
