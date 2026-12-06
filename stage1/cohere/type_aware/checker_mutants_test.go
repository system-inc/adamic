package type_aware

import (
	"strconv"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
)

// A checkerMutant is the checker archive (./bridge/typescript_go/archive as a c-archive) with one change planted, which
// a mutant check links its native binary against. Each is a build_cache.GoBuildInMutated product keyed by its change
// and built ahead by its TestProduct_CheckerMutant declaration below, so a check runs no go. Until landable-16 each
// check ran its own go build -overlay, which a runner refuses (landable-15: seventeen of them, all in this table).
type checkerMutant struct {
	name     string
	sanitize bool
	build_cache.Mutation
}

const (
	// Reads: bridge/typescript_go/checker/program.go
	checkerFacts   = "bridge/typescript_go/checker/program.go"
	checkerProgram = "bridge/typescript_go/checker/program.go"
	// Reads: bridge/typescript_go/archive/main.go
	checkerArchive = "bridge/typescript_go/archive/main.go"
)

// A malformed frame replaces the answer the archive hands back with value, so the native decoder must refuse it.
func checkerFrameMutant(name, buffer, value string) checkerMutant {
	return checkerMutant{name: name, Mutation: build_cache.Mutation{
		File:   checkerArchive,
		Before: "*" + buffer + " = buffer(answer)",
		After:  "_ = answer; *" + buffer + " = buffer(" + strconv.Quote(value) + ")",
	}}
}

var checkerMutants = []checkerMutant{
	// TestInspectRequestRefusals.
	{name: "wrong-kind", Mutation: build_cache.Mutation{
		File:   checkerFacts,
		Before: `candidate.Kind.String() == "Kind"+kind`,
		After:  `kind != ""`,
	}},
	{name: "unknown-question", Mutation: build_cache.Mutation{
		File:   checkerFacts,
		Before: `return "", fmt.Errorf("unsupported checker question: %s", question)`,
		After:  `return out.String(), nil`,
	}},
	// TestSixRuleAgreementAndMutants.
	{name: "declaration-source", Mutation: build_cache.Mutation{
		File:   checkerFacts,
		Before: "scanner.GetTokenPosOfNode(name, source, false)",
		After:  "scanner.GetTokenPosOfNode(name, file, false)",
	}},
	{name: "type-name", Mutation: build_cache.Mutation{
		File:   checkerFacts,
		Before: "out.text(typeChecker.TypeToString(program.typesById[id-1]))",
		After:  "out.text(typeChecker.TypeToString(program.typesById[0]))",
	}},
	{name: "raw-shape-constraint", Mutation: build_cache.Mutation{
		File:   checkerFacts,
		Before: `if mode != "raw-type" && mode != "raw-shape"`,
		After:  `if mode != "raw-type"`,
	}},
	{name: "assignability-direction", Mutation: build_cache.Mutation{
		File:   checkerFacts,
		Before: "checker.CheckerIsTypeAssignableTo(\n\t\t\ttypeChecker,\n\t\t\ttypeChecker.GetTypeAtLocation(node),\n\t\t\ttypeChecker.GetTypeAtLocation(target),\n\t\t)",
		After:  "checker.CheckerIsTypeAssignableTo(\n\t\t\ttypeChecker,\n\t\t\ttypeChecker.GetTypeAtLocation(target),\n\t\t\ttypeChecker.GetTypeAtLocation(node),\n\t\t)",
	}},
	{name: "resolved-signature", Mutation: build_cache.Mutation{
		File:   checkerFacts,
		Before: "signature := typeChecker.GetResolvedSignature(node)",
		After:  `var firstCall *ast.Node; var findCall func(*ast.Node) bool; findCall = func(n *ast.Node) bool { if n.Kind == ast.KindCallExpression { firstCall = n; return true }; return n.ForEachChild(findCall) }; findCall(source.AsNode()); selected := node; if node.Kind == ast.KindCallExpression && firstCall != nil { selected = firstCall }; signature := typeChecker.GetResolvedSignature(selected)`,
	}},
	// TestTypeAwareAgreementAndMutants' stale-handle check plants this same change, so both read one product.
	{name: "retained-handle", Mutation: build_cache.Mutation{
		File:   checkerArchive,
		Before: "delete(programs.live, uint64(handle))",
		After:  "// Mutant retains released roots.",
	}},
	{name: "facts-length", sanitize: true, Mutation: build_cache.Mutation{
		File:   checkerArchive,
		Before: "*facts = buffer(answer)",
		After:  "*facts = buffer(answer); facts.length++",
	}},
	checkerFrameMutant("facts-empty-bad", "facts", ""),
	checkerFrameMutant("facts-integer-bad", "facts", "1\nx"),
	checkerFrameMutant("facts-length-bad", "facts", "-1\n"),
	checkerFrameMutant("facts-version-bad", "facts", "1\n2"),
	// TestTypeAwareAgreementAndMutants.
	checkerFrameMutant("empty-frame", "parts", ""),
	checkerFrameMutant("missing-header", "parts", "x"),
	checkerFrameMutant("bad-length", "parts", "1\n-1\n"),
	{name: "ignored-kind", Mutation: build_cache.Mutation{
		File:   checkerProgram,
		Before: `strings.TrimPrefix(candidate.Kind.String(), "Kind") == kind`,
		After:  `kind != ""`,
	}},
}

// checkerSanitized is the environment a sanitized checker archive's cgo builds under, for a native that links it under
// ASan and UBSan.
var checkerSanitized = []string{"CC=clang", "CGO_CFLAGS=-O1 -g -fsanitize=address,undefined -fno-sanitize-recover=all"}

// checkerMutantArchive is the path of the named checker mutant's archive.
func checkerMutantArchive(test *testing.T, name string) string {
	test.Helper()
	for _, mutant := range checkerMutants {
		if mutant.name != name {
			continue
		}
		var environment []string
		if mutant.sanitize {
			environment = checkerSanitized
		}
		return build_cache.GoBuildInMutated(
			test,
			"",
			name+"-checker.a",
			"./bridge/typescript_go/archive",
			[]string{"-buildmode=c-archive"},
			[]build_cache.Mutation{mutant.Mutation},
			environment...,
		)
	}
	test.Fatalf("no checker mutant %s", name)
	return ""
}

// plantedCheckerArchive is the checker archive with mutation planted, under output, for a mutant another check owns:
// the type-symbol mutant, the volume guard's strict-this and the volume agreement's. It is checkerMutantArchive's
// GoBuildInMutated, keyed by the archive's own graph and the change, where each was an ordinary product keyed by this
// package's test binary, which links the compiler, so every compiler edit rebuilt it (#gr5y0yf).
func plantedCheckerArchive(test *testing.T, output string, mutation build_cache.Mutation) string {
	test.Helper()
	return build_cache.GoBuildInMutated(
		test,
		"",
		output,
		"./bridge/typescript_go/archive",
		[]string{"-buildmode=c-archive"},
		[]build_cache.Mutation{mutation},
	)
}

func TestProduct_CheckerMutantWrongKind(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "wrong-kind")
}
func TestProduct_CheckerMutantUnknownQuestion(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "unknown-question")
}
func TestProduct_CheckerMutantDeclarationSource(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "declaration-source")
}
func TestProduct_CheckerMutantTypeName(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "type-name")
}
func TestProduct_CheckerMutantRawShapeConstraint(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "raw-shape-constraint")
}
func TestProduct_CheckerMutantAssignabilityDirection(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "assignability-direction")
}
func TestProduct_CheckerMutantResolvedSignature(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "resolved-signature")
}
func TestProduct_CheckerMutantRetainedHandle(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "retained-handle")
}
func TestProduct_CheckerMutantFactsLength(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "facts-length")
}
func TestProduct_CheckerMutantFactsEmptyBad(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "facts-empty-bad")
}
func TestProduct_CheckerMutantFactsIntegerBad(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "facts-integer-bad")
}
func TestProduct_CheckerMutantFactsLengthBad(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "facts-length-bad")
}
func TestProduct_CheckerMutantFactsVersionBad(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "facts-version-bad")
}
func TestProduct_CheckerMutantEmptyFrame(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "empty-frame")
}
func TestProduct_CheckerMutantMissingHeader(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "missing-header")
}
func TestProduct_CheckerMutantBadLength(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "bad-length")
}
func TestProduct_CheckerMutantIgnoredKind(test *testing.T) {
	test.Parallel()
	checkerMutantArchive(test, "ignored-kind")
}
