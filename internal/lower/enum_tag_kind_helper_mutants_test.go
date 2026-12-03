package lower

import (
	"errors"
	"github.com/system-inc/adamic/internal/buildcache"
	"github.com/system-inc/adamic/internal/childguard"
	"os/exec"
	"strings"
	"testing"
)

type kindHelperMutation struct {
	name, file, before, after, pin, witness string
	rows                                    []string
}

var kindHelperMutations = []kindHelperMutation{
	{
		"Depth",
		"internal/lower/enum_tag_kind_helper.go",
		"if setBody.depth >= kindHelperMaxDepth {",
		"if false && setBody.depth >= kindHelperMaxDepth {",
		"TestKindHelperFallbacksRejectWholeBody/depth",
		"kind-helper fallback depth",
		[]string{},
	},
	{
		"Cycle",
		"internal/lower/enum_tag_kind_helper.go",
		"if setBody.active[function] {\n\t\treturn false\n\t}",
		"if setBody.active[function] {\n\t\treturn true\n\t}",
		"TestKindHelperFallbacksRejectWholeBody/cycle",
		"kind-helper fallback cycle",
		[]string{},
	},
	{
		"NonHelper",
		"internal/lower/enum_tag_kind_helper.go",
		"if !child.kindHelperBody(function.Body()) {\n\t\treturn false\n\t}",
		"if !child.kindHelperBody(function.Body()) {\n setBody.enum=child.enum; for _,kind:=range child.members {setBody.add(kind)}; return true\n}",
		"TestKindHelperFallbacksRejectWholeBody/(non_helper|other_read)",
		"kind-helper fallback",
		[]string{"non_helper", "other_read"},
	},
	{
		"WrittenParameter",
		"internal/lower/enum_tag_kind_helper.go",
		"return setBody.body(body)",
		"if len(statements)>1 && statements[len(statements)-1].Kind==ast.KindReturnStatement {return setBody.comparisons(statements[len(statements)-1].AsReturnStatement().Expression)}; return setBody.body(body)",
		"TestKindHelperFallbacksRejectWholeBody/written_parameter",
		"kind-helper fallback written_parameter",
		[]string{},
	},
	{
		"WrongArgument",
		"internal/lower/enum_tag_kind_helper.go",
		"if !setBody.read(call.Arguments.Nodes[0]) {",
		"if false && !setBody.read(call.Arguments.Nodes[0]) {",
		"TestKindHelperFallbacksRejectWholeBody/(wrong_field|arithmetic_argument)",
		"kind-helper fallback",
		[]string{"wrong_field", "arithmetic_argument"},
	},
	{
		"Call",
		"internal/lower/enum_tag_kind_set.go",
		"return setBody.kindHelperCall(unwrapped)",
		"return false",
		"TestKindHelperShapesAgreeWithNode/default_chain",
		"kind-helper grammar default_chain",
		[]string{},
	},
	{
		"Scalar",
		"internal/lower/enum_tag_kind_set.go",
		"if setBody.scalar {\n\t\treturn setBody.parameterRead(unwrapped)\n\t}",
		"if setBody.scalar {\n\t\treturn false\n\t}",
		"TestKindHelperShapesAgreeWithNode/default_chain",
		"kind-helper grammar default_chain",
		[]string{},
	},
	{
		"Default",
		"internal/lower/enum_tag_kind_helper.go",
		"} else if clause.Kind == ast.KindDefaultClause && expression.Kind == ast.KindCallExpression {",
		"} else if false && clause.Kind == ast.KindDefaultClause && expression.Kind == ast.KindCallExpression {",
		"TestKindHelperShapesAgreeWithNode/default_chain",
		"kind-helper grammar default_chain",
		[]string{},
	},
	{
		"Tail",
		"internal/lower/enum_tag_kind_helper.go",
		"tail = fork.members",
		"return false",
		"TestKindHelperShapesAgreeWithNode/switch_tail",
		"kind-helper grammar switch_tail",
		[]string{},
	},
	{
		"ReturnBody",
		"internal/lower/enum_tag_kind_helper.go",
		"return setBody.body(body)",
		"return false",
		"TestKindHelperShapesAgreeWithNode/return_chain",
		"kind-helper grammar return_chain",
		[]string{},
	},
	{
		"Arrow",
		"internal/lower/enum_tag_kind_helper.go",
		"function.Parent.Flags&ast.NodeFlagsConst == 0",
		"true",
		"TestKindHelperShapesAgreeWithNode/arrow",
		"kind-helper grammar arrow",
		[]string{},
	},
	{
		"DefaultMask",
		"internal/lower/enum_tag_kind_helper.go",
		"if !excluded {",
		"if true || !excluded {",
		"TestKindHelperDefaultExcludesExplicitFalse",
		"kind-helper default exclusion",
		[]string{},
	},
	{
		"DefaultParameter",
		"internal/lower/enum_tag_kind_helper.go",
		"if declaration.Initializer != nil || declaration.QuestionToken != nil || declaration.DotDotDotToken != nil {",
		"if false && declaration.Initializer != nil || declaration.QuestionToken != nil || declaration.DotDotDotToken != nil {",
		"TestKindHelperFallbacksRejectWholeBody/default_parameter",
		"kind-helper fallback default_parameter",
		[]string{},
	},
	{
		"Enum",
		"internal/lower/enum_tag_kind_set.go",
		"if identity == nil || setBody.enum != nil && setBody.enum != identity {",
		"if identity == nil {",
		"TestKindHelperFallbacksRejectWholeBody/two_enums",
		"kind-helper fallback two_enums",
		[]string{},
	},
	{
		"Overload",
		"internal/lower/enum_tag_kind_helper.go",
		"if symbol == nil || len(symbol.Declarations) != 1 {\n\t\treturn false\n\t}\n\tfunction := symbol.Declarations[0]",
		"if symbol == nil || len(symbol.Declarations)==0 {return false}; function:=symbol.Declarations[len(symbol.Declarations)-1]",
		"TestKindHelperFallbacksRejectWholeBody/overload",
		"kind-helper fallback overload",
		[]string{},
	},
	{
		"Let",
		"internal/lower/enum_tag_kind_helper.go",
		"function.Parent.Flags&ast.NodeFlagsConst == 0",
		"false",
		"TestKindHelperFallbacksRejectWholeBody/let_helper",
		"kind-helper fallback let_helper",
		[]string{},
	},
	{
		"AliasArgument",
		"internal/lower/enum_tag_kind_helper.go",
		"if setBody.alias != nil {\n\t\treturn false\n\t}",
		"if false && setBody.alias != nil {\n\t\treturn false\n\t}",
		"TestKindHelperFallbacksRejectWholeBody/alias_argument",
		"kind-helper fallback alias_argument",
		[]string{},
	},
	{
		"MixedDisjunction",
		"internal/lower/enum_tag_kind_set.go",
		"return setBody.comparisons(expression.Left) && setBody.comparisons(expression.Right)",
		"return setBody.comparisons(expression.Left)",
		"TestKindHelperFallbacksRejectWholeBody/mixed_disjunction",
		"kind-helper fallback mixed_disjunction",
		[]string{},
	},
	{
		"DuplicateCase",
		"internal/lower/enum_tag_kind_helper.go",
		"if checker.Checker_isTypeIdenticalTo(setBody.l.checker, held, kind) {",
		"if false && checker.Checker_isTypeIdenticalTo(setBody.l.checker, held, kind) {",
		"TestKindHelperFallbacksRejectWholeBody/h05",
		"kind-helper fallback h05",
		[]string{},
	},
	{
		"EmptyDefaultTail",
		"internal/lower/enum_tag_kind_helper.go",
		"fallback = dynamic // An empty default inherits its successor, not the tail.",
		"// mutant: an empty default retains the unreachable tail",
		"TestKindHelperEmptyDefaultTailRoutes/empty_false",
		"kind-helper empty default resurrected an unreachable tail",
		[]string{},
	},
}

func kindHelperMutantBinary(test *testing.T, mutation kindHelperMutation) string {
	test.Helper()
	return buildcache.GoTestMutated(
		test,
		"",
		"kind-helper-"+mutation.name+".test",
		"./internal/lower",
		nil,
		[]buildcache.Mutation{{File: mutation.file, Before: mutation.before, After: mutation.after}},
	)
}
func TestProduct_KindHelperDepthMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[0])
}
func TestProduct_KindHelperCycleMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[1])
}
func TestProduct_KindHelperNonHelperMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[2])
}
func TestProduct_KindHelperWrittenParameterMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[3])
}
func TestProduct_KindHelperWrongArgumentMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[4])
}
func TestProduct_KindHelperCallMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[5])
}
func TestProduct_KindHelperScalarMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[6])
}
func TestProduct_KindHelperDefaultMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[7])
}
func TestProduct_KindHelperTailMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[8])
}
func TestProduct_KindHelperReturnBodyMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[9])
}
func TestProduct_KindHelperArrowMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[10])
}
func TestProduct_KindHelperDefaultMaskMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[11])
}
func TestProduct_KindHelperDefaultParameterMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[12])
}
func TestProduct_KindHelperEnumMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[13])
}
func TestProduct_KindHelperOverloadMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[14])
}
func TestProduct_KindHelperLetMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[15])
}
func TestProduct_KindHelperAliasArgumentMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[16])
}
func TestProduct_KindHelperMixedDisjunctionMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[17])
}

func TestProduct_KindHelperDuplicateCaseMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[18])
}

func TestProduct_KindHelperEmptyDefaultTailMutant(test *testing.T) {
	test.Parallel()
	kindHelperMutantBinary(test, kindHelperMutations[19])
}

func TestKindHelperMutantsAreCaught(test *testing.T) {
	test.Parallel()
	for _, kindHelperMutation := range kindHelperMutations {
		test.Run(kindHelperMutation.name, func(test *testing.T) {
			test.Parallel()
			binary := kindHelperMutantBinary(test, kindHelperMutation)
			command := exec.CommandContext(
				test.Context(),
				binary,
				"-test.run",
				"^"+strings.ReplaceAll(kindHelperMutation.pin, "/", "$/^")+"$",
				"-test.count=1",
				"-test.v",
			)
			stdout, stderr, captureError := childguard.Capture(test.Context(), command)
			var exit *exec.ExitError
			if !errors.As(captureError, &exit) ||
				exit.ExitCode() != 1 ||
				!strings.Contains(string(stdout), kindHelperMutation.witness) {
				test.Fatalf(
					"%s helper mutant missed %s: %v\n%s\n%s",
					kindHelperMutation.name,
					kindHelperMutation.pin,
					captureError,
					stdout,
					stderr,
				)
			}
			for _, row := range kindHelperMutation.rows {
				if !strings.Contains(string(stdout), "kind-helper fallback "+row+" was recognized") {
					test.Fatalf("%s helper mutant missed %s:\n%s", kindHelperMutation.name, row, stdout)
				}
			}
			test.Logf("%s helper mutant caught by %s:\n%s", kindHelperMutation.name, kindHelperMutation.pin, stdout)
		})
	}
}
