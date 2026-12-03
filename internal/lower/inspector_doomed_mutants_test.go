package lower

import (
	"context"
	"errors"
	"github.com/system-inc/adamic/internal/buildcache"
	"github.com/system-inc/adamic/internal/childguard"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func inspectorDoomedMutant(test *testing.T, mode string) string {
	test.Helper()
	file := "internal/lower/inspector_doomed.go"
	var mutations []buildcache.Mutation
	switch mode {
	case "Gate":
		mutations = []buildcache.Mutation{{
			File:   file,
			Before: "func (l *lowering) inspectorProgramHasRequire() bool {",
			After:  "func (l *lowering) inspectorProgramHasRequire() bool {\n return false // mutant: ignore every inspector require",
		}}
	case "AnyRequire":
		mutations = []buildcache.Mutation{{
			File:   file,
			Before: "if initializer.Kind == ast.KindCallExpression && l.nodeLibraryMember(initializer) == nodeRequireMember && nodeInspectorRequireThrows(initializer) {\n\t\t\treturn l.nodeCommonJSRequireRoot(initializer), false\n\t\t}",
			After:  "if initializer.Kind == ast.KindCallExpression && l.nodeLibraryMember(initializer) == nodeRequireMember { return initializer, false }",
		}}
	case "Let":
		mutations = []buildcache.Mutation{{
			File:   file,
			Before: "if list.Flags&ast.NodeFlagsConst != 0 {",
			After:  "if list.Flags&(ast.NodeFlagsConst|ast.NodeFlagsLet) != 0 {",
		}}
	case "Receiver":
		mutations = []buildcache.Mutation{{
			File:   file,
			Before: "if require == nil {\n\t\treturn nil, nil\n\t}",
			After:  "// mutant: every inspector receiver is doomed",
		}}
	case "ReadDrop":
		mutations = []buildcache.Mutation{
			{File: file, Before: "read, err := l.expression(root)", After: "_, err := ir.Expression(nil), error(nil)"},
			{File: file, Before: "ir.Evaluate{Value: read}, ", After: ""},
		}
	case "ValueHook":
		mutations = []buildcache.Mutation{{
			File:   "internal/lower/expression.go",
			Before: "\tif value, handled, err := l.inspectorDoomedValue(node); handled {\n\t\treturn value, err\n\t}\n",
			After:  "\t// mutant: omit the value trap hook\n",
		}}
	case "Fallthrough":
		mutations = []buildcache.Mutation{{
			File:   file,
			Before: "func (l *lowering) checkInspectorDoomedContracts() error {",
			After:  "func (l *lowering) checkInspectorDoomedContracts() error {\n return nil // mutant: a contract skip may fall through without its Panic",
		}}
	case "AnyLet":
		mutations = []buildcache.Mutation{{
			File:   file,
			Before: "if list.Flags&ast.NodeFlagsConst != 0 {",
			After:  "if list.Flags&(ast.NodeFlagsConst|ast.NodeFlagsLet) != 0 {",
		}}
	case "WriteScan":
		mutations = []buildcache.Mutation{{
			File:   file,
			Before: "function.Body().ForEachChild(visit)",
			After:  "_ = visit // mutant: ignore assignments",
		}}
	case "FlowGate":
		mutations = []buildcache.Mutation{{File: file, Before: "if viaLet {", After: "if false && viaLet {"}}
	case "DeclaredType":
		mutations = []buildcache.Mutation{{
			File:   file,
			Before: "if initializer == nil && !inspectorDeclaredUndefined(l.checker.GetTypeOfSymbol(symbol)) {",
			After:  "if false && initializer == nil && !inspectorDeclaredUndefined(l.checker.GetTypeOfSymbol(symbol)) {",
		}}
	case "DerivedWrite":
		mutations = []buildcache.Mutation{{
			File:   file,
			Before: "if doomed, viaLet := l.inspectorDoomedBinding(root, seen); doomed != nil && (!viaLet || ast.IsIdentifier(ast.SkipOuterExpressions(value, ast.OEKAll))) {",
			After:  "if doomed, _ := l.inspectorDoomedBinding(root, seen); doomed != nil {",
		}}
	case "FifthWrite":
		mutations = []buildcache.Mutation{{
			File:   "internal/lower/inspector_doomed_let_test.go",
			Before: "return string(data)",
			After:  `return strings.Replace(string(data), "return disable();", "function fifth(other: Session): void { activeSession = other; } return disable();", 1)`,
		}}

	default:
		test.Fatalf("unknown inspector mutant %s", mode)
	}
	return buildcache.GoTestMutated(test, "", "inspector-doomed-"+mode+".test", "./internal/lower", nil, mutations)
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
	stdout, stderr, captureError := childguard.Capture(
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
	inspectorDoomedCaught(test, "FifthWrite", "TestInspectorDoomedLetTSCShape", "tsc shape post must be doomed")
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
