package lower

import (
	"context"
	"errors"
	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func inspectorDoomedMutant(test *testing.T, mode string) string {
	test.Helper()
	file := "internal/lower/lowering_inspector_doomed.go"
	var mutations []build_cache.Mutation
	switch mode {
	case "Gate":
		mutations = []build_cache.Mutation{{
			File:   file,
			Before: "func (lowering *lowering) inspectorProgramHasRequire() bool {",
			After:  "func (lowering *lowering) inspectorProgramHasRequire() bool {\n return false // mutant: ignore every inspector require",
		}}
	case "AnyRequire":
		mutations = []build_cache.Mutation{{
			File:   file,
			Before: "if initializer.Kind == ast.KindCallExpression &&\n\t\t\tlowering.nodeLibraryMember(initializer) == nodeRequireMember &&\n\t\t\tnodeInspectorRequireThrows(initializer) {\n\t\t\treturn lowering.nodeCommonJsRequireRoot(initializer), false\n\t\t}",
			After:  "if initializer.Kind == ast.KindCallExpression && lowering.nodeLibraryMember(initializer) == nodeRequireMember { return initializer, false }",
		}}
	case "Let":
		mutations = []build_cache.Mutation{{
			File:   file,
			Before: "if list.Flags&ast.NodeFlagsConst != 0 {",
			After:  "if list.Flags&(ast.NodeFlagsConst|ast.NodeFlagsLet) != 0 {",
		}}
	case "Receiver":
		mutations = []build_cache.Mutation{{
			File:   file,
			Before: "if require == nil {\n\t\treturn nil, nil\n\t}",
			After:  "// mutant: every inspector receiver is doomed",
		}}
	case "ReadDrop":
		mutations = []build_cache.Mutation{
			{
				File:   file,
				Before: "read, expressionError := lowering.expression(root)",
				After:  "_, expressionError := ir.Expression(nil), error(nil)",
			},
			{File: file, Before: "ir.Evaluate{Value: read}, ", After: ""},
		}
	case "ValueHook":
		mutations = []build_cache.Mutation{{
			File:   "internal/lower/lowering_expression.go",
			Before: "\tif value, handled, inspectorDoomedValueError := lowering.inspectorDoomedValue(node); handled {\n\t\treturn value, inspectorDoomedValueError\n\t}\n",
			After:  "\t// mutant: omit the value trap hook\n",
		}}
	case "Fallthrough":
		mutations = []build_cache.Mutation{{
			File:   file,
			Before: "func (lowering *lowering) checkInspectorDoomedContracts() error {",
			After:  "func (lowering *lowering) checkInspectorDoomedContracts() error {\n return nil // mutant: a contract skip may fall through without its Panic",
		}}
	case "AnyLet":
		mutations = []build_cache.Mutation{{
			File:   file,
			Before: "if list.Flags&ast.NodeFlagsConst != 0 {",
			After:  "if list.Flags&(ast.NodeFlagsConst|ast.NodeFlagsLet) != 0 {",
		}}
	case "WriteScan":
		mutations = []build_cache.Mutation{{
			File:   file,
			Before: "function.Body().ForEachChild(visit)",
			After:  "_ = visit // mutant: ignore assignments",
		}}
	case "FlowGate":
		mutations = []build_cache.Mutation{{File: file, Before: "if viaLet {", After: "if false && viaLet {"}}
	case "DeclaredType":
		mutations = []build_cache.Mutation{{
			File:   file,
			Before: "if initializer == nil && !inspectorDeclaredUndefined(lowering.checker.GetTypeOfSymbol(symbol)) {",
			After:  "if false && initializer == nil && !inspectorDeclaredUndefined(lowering.checker.GetTypeOfSymbol(symbol)) {",
		}}
	case "DerivedWrite":
		mutations = []build_cache.Mutation{{
			File:   file,
			Before: "if doomed, viaLet := lowering.inspectorDoomedBinding(\n\t\t\t\troot,\n\t\t\t\tseen,\n\t\t\t); doomed != nil && (!viaLet || ast.IsIdentifier(ast.SkipOuterExpressions(value, ast.OEKAll))) {",
			After:  "if doomed, _ := lowering.inspectorDoomedBinding(root, seen); doomed != nil {",
		}}
	case "FifthWrite":
		mutations = []build_cache.Mutation{{
			File:   "internal/lower/inspector_doomed_let_test.go",
			Before: "return string(data)",
			After:  `return strings.Replace(string(data), "return disable();", "function fifth(other: Session): void { activeSession = other; } return disable();", 1)`,
		}}

	default:
		test.Fatalf("unknown inspector mutant %s", mode)
	}
	return build_cache.GoTestMutated(test, "", "inspector-doomed-"+mode+".test", "./internal/lower", nil, mutations)
}
func TestProduct_InspectorDoomedAnyRequireMutant(test *testing.T) {
	test.Parallel()
	inspectorDoomedMutant(test, "AnyRequire")
}
func TestProduct_InspectorDoomedLetMutant(test *testing.T) {
	test.Parallel()
	inspectorDoomedMutant(test, "Let")
}
func TestProduct_InspectorDoomedReceiverMutant(test *testing.T) {
	test.Parallel()
	inspectorDoomedMutant(test, "Receiver")
}
func TestProduct_InspectorDoomedReadDropMutant(test *testing.T) {
	test.Parallel()
	inspectorDoomedMutant(test, "ReadDrop")
}
func TestProduct_InspectorDoomedFallthroughMutant(test *testing.T) {
	test.Parallel()
	inspectorDoomedMutant(test, "Fallthrough")
}
func inspectorDoomedCaught(test *testing.T, mode, pin string, lines ...string) {
	test.Helper()
	binary := inspectorDoomedMutant(test, mode)
	timeoutContext, cancel := context.WithTimeout(test.Context(), 60*time.Second)
	defer cancel()
	stdout, stderr, captureError := child_guard.Capture(
		timeoutContext,
		exec.CommandContext(timeoutContext, binary, "-test.run", "^"+pin+"$", "-test.count=1", "-test.v"),
	)
	var exited *exec.ExitError
	if !errors.As(captureError, &exited) || exited.ExitCode() != 1 {
		test.Fatalf("%s mutant: err=%v stdout=%s stderr=%s", mode, captureError, stdout, stderr)
	}
	for _, line := range lines {
		if !strings.Contains(string(stdout), line) {
			test.Fatalf("%s mutant missing catch %q: stdout=%s stderr=%s", mode, line, stdout, stderr)
		}
		test.Log(pin + " goes red: " + line)
	}
}
func TestInspectorDoomedAnyRequireMutantIsCaught(test *testing.T) {
	test.Parallel()
	inspectorDoomedCaught(
		test,
		"AnyRequire",
		"TestInspectorOtherRequireBindingsAreNotDoomed",
		"fs require must not create a doomed binding",
		"source-map-support require must not create a doomed binding",
	)
}
func TestInspectorDoomedLetMutantIsCaught(test *testing.T) {
	test.Parallel()
	inspectorDoomedCaught(test, "Let", "TestInspectorLetReceiverStaysRefused", "let receiver must not be doomed")
}
func TestInspectorDoomedReceiverMutantIsCaught(test *testing.T) {
	test.Parallel()
	inspectorDoomedCaught(
		test,
		"Receiver",
		"TestInspectorNonDoomedMergedMemberStaysNotYet",
		"non-doomed Session.post must keep rule 800 NotYet",
	)
}
func TestInspectorDoomedReadDropMutantIsCaught(test *testing.T) {
	test.Parallel()
	inspectorDoomedCaught(
		test,
		"ReadDrop",
		"TestInspectorDoomedEscapedReadRefused",
		"d1.ts must stop at the ordinary read",
	)
	inspectorDoomedCaught(
		test,
		"ReadDrop",
		"TestInspectorDoomedHoistedReadKeepsDeadZone",
		"hoisted use lost its ordinary dead-zone read",
	)
}
func TestInspectorDoomedFallthroughMutantIsCaught(test *testing.T) {
	test.Parallel()
	inspectorDoomedCaught(test, "Fallthrough", "TestInspectorDoomedMemberValueHasPanic", "lost trap must fail closed")
}

func TestProduct_InspectorDoomedValueHookMutant(test *testing.T) {
	test.Parallel()
	inspectorDoomedMutant(test, "ValueHook")
}
func TestInspectorDoomedValueHookMutantIsCaught(test *testing.T) {
	test.Parallel()
	inspectorDoomedCaught(
		test,
		"ValueHook",
		"TestInspectorDoomedValueHookRequired",
		"skipped inspector contract without its doomed-use Panic",
	)
}

func TestInspectorLetAnyLetMutantIsCaught(test *testing.T) {
	test.Parallel()
	inspectorDoomedCaught(test, "AnyLet", "TestInspectorLetParameterStaysRefused", "unclassified let must stay refused")
}
func TestInspectorLetWriteScanMutantIsCaught(test *testing.T) {
	test.Parallel()
	inspectorDoomedCaught(
		test,
		"WriteScan",
		"TestInspectorLetParameterStaysRefused",
		"unclassified let must stay refused",
	)
}
func TestInspectorLetFlowGateMutantIsCaught(test *testing.T) {
	test.Parallel()
	inspectorDoomedCaught(
		test,
		"FlowGate",
		"TestInspectorLetOptionalStaysRefused",
		"unclassified let must stay refused",
	)
}
func TestInspectorLetDeclaredTypeMutantIsCaught(test *testing.T) {
	test.Parallel()
	inspectorDoomedCaught(test, "DeclaredType", "TestInspectorLetLanguageClosure", "Language closure must stay refused")
}
func TestInspectorLetFifthWriteMutantIsCaught(test *testing.T) {
	test.Parallel()
	inspectorDoomedCaught(test, "FifthWrite", "TestInspectorDoomedLetTscShape", "tsc shape post must be doomed")
}

func TestProduct_InspectorLetAnyLetMutant(test *testing.T) {
	test.Parallel()
	inspectorDoomedMutant(test, "AnyLet")
}

func TestProduct_InspectorLetWriteScanMutant(test *testing.T) {
	test.Parallel()
	inspectorDoomedMutant(test, "WriteScan")
}

func TestProduct_InspectorLetFlowGateMutant(test *testing.T) {
	test.Parallel()
	inspectorDoomedMutant(test, "FlowGate")
}

func TestProduct_InspectorLetDeclaredTypeMutant(test *testing.T) {
	test.Parallel()
	inspectorDoomedMutant(test, "DeclaredType")
}

func TestProduct_InspectorLetFifthWriteMutant(test *testing.T) {
	test.Parallel()
	inspectorDoomedMutant(test, "FifthWrite")
}

func TestInspectorLetDerivedWriteMutantIsCaught(test *testing.T) {
	test.Parallel()
	inspectorDoomedCaught(
		test,
		"DerivedWrite",
		"TestInspectorLetDerivedWriteStaysRefused",
		"unclassified let must stay refused",
	)
}

func TestProduct_InspectorLetDerivedWriteMutant(test *testing.T) {
	test.Parallel()
	inspectorDoomedMutant(test, "DerivedWrite")
}

func TestProduct_InspectorDoomedGateMutant(test *testing.T) {
	test.Parallel()
	inspectorDoomedMutant(test, "Gate")
}
func TestInspectorDoomedGateMutantIsCaught(test *testing.T) {
	test.Parallel()
	inspectorDoomedCaught(
		test,
		"Gate",
		"TestInspectorDoomedMemberValueHasPanic",
		"doomed member value lost its read-then-Panic",
	)
	inspectorDoomedCaught(
		test,
		"Gate",
		"TestInspectorDoomedEnableMeterSites",
		"full enable shape must stop only at captured-let guard",
	)
}
