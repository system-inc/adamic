package lower

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/javascript"
)

func functionConstructorBareCacheProgram(tail string) string {
	return strings.Replace(functionConstructorProgram(functionConstructorHonest, "", tail),
		"(new (kind: number, pos: number, end: number) => Nd) | undefined",
		"new (kind: number, pos: number, end: number) => Nd", 1)
}

// A module let with no initializer works through its own getter fill.
// Leaving its nil source unknown refuses the first new.
func TestFunctionConstructorBareCacheModuleAgrees(test *testing.T) {
	test.Parallel()
	for _, operator := range []string{"||", "??"} {
		test.Run(operator, func(test *testing.T) {
			test.Parallel()
			source := strings.Replace(
				functionConstructorBareCacheProgram(""),
				"NodeConstructor ||",
				"NodeConstructor "+operator,
				1,
			)
			program := lowersAndAgreesWithNodeAs(test, source, ".ts")
			code, out, errs := brandedNative(test, program)
			if code != 0 || out != "7 -1 -1\n9\n" {
				test.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and Node's output", code, out, errs)
			}
		})
	}
}

// The same fill works inside an arrow member of a typed factory literal.
// Checking only direct function bodies for the fill refuses this parser shape.
func TestFunctionConstructorBareCacheLiteralArrowsAgree(test *testing.T) {
	test.Parallel()
	source := strings.Replace(
		functionConstructorBareCacheProgram(""),
		"function createBaseNode(kind: number): Nd {\n    return new (NodeConstructor || (NodeConstructor = objectAllocator.getNodeConstructor()))(kind, -1, -1);\n}\n",
		"interface Factory { createBaseNode(kind: number): Nd }\n"+
			"const factory: Factory = { createBaseNode: kind => new (NodeConstructor || (NodeConstructor = objectAllocator.getNodeConstructor()))(kind, -1, -1) };\n",
		1,
	)
	source = strings.ReplaceAll(source, "= createBaseNode(", "= factory.createBaseNode(")
	program := lowersAndAgreesWithNodeAs(test, source, ".ts")
	code, out, errs := brandedNative(test, program)
	if code != 0 || out != "7 -1 -1\n9\n" {
		test.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and Node's output", code, out, errs)
	}
}

// A raw new reads the cache outside its fill test. The let holds undefined until it's filled (#2fpp499), so the new
// reaches the getter's constructor alone, and agrees with Node once a fill has run.
func TestFunctionConstructorBareCacheRawNewAgrees(test *testing.T) {
	test.Parallel()
	source := functionConstructorBareCacheProgram(
		"function rawNew(): Nd { return new NodeConstructor(1, 2, 3); }\nconsole.log(String(rawNew().end));\n",
	)
	program := lowersAndAgreesWithNodeAs(test, source, ".ts")
	code, out, errs := brandedNative(test, program)
	if code != 0 || out != "7 -1 -1\n9\n3\n" {
		test.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and Node's output", code, out, errs)
	}
}

// The same raw new before any fill reads an unset cache. Node throws its TypeError there, and both backends stop
// loudly, naming the let. Dropping the check news a null constructor natively.
func TestFunctionConstructorBareCacheRawNewUnsetStops(test *testing.T) {
	test.Parallel()
	source := functionConstructorBareCacheProgram("")
	const first = "const first = createBaseNode(7);\n"
	source = strings.Replace(
		source,
		first,
		"function rawNew(): Nd { return new NodeConstructor(1, 2, 3); }\nconsole.log(String(rawNew().end));\n"+first,
		1,
	)
	path := writeAgreementSource(test, "main.ts", source)
	node := runAgreementNode(test, path)
	if node.code == 0 || len(node.stdout) != 0 ||
		!strings.Contains(string(node.stderr), "TypeError: NodeConstructor is not a constructor") {
		test.Fatalf(
			"source Node: exit %d stdout %q stderr %q, want only the TypeError",
			node.code,
			node.stdout,
			node.stderr,
		)
	}
	const words = "read before assignment: variable 'NodeConstructor' in NodeConstructor"
	program := lowerAgreementEntry(test, path)
	generated := filepath.Join(test.TempDir(), "generated.mjs")
	if writeError := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	backend := runAgreementNode(test, generated)
	if backend.code != 70 || len(backend.stdout) != 0 || !strings.Contains(string(backend.stderr), words) {
		test.Errorf(
			"JavaScript backend: exit %d stdout %q stderr %q, want only the stop",
			backend.code,
			backend.stdout,
			backend.stderr,
		)
	}
	code, out, errs := brandedNative(test, program)
	if code != 70 || out != "" || !strings.Contains(errs, words) {
		test.Errorf("native: exit %d stdout %q stderr %q, want only the stop", code, out, errs)
	}
}

// A second write from another cache reads its value outside a constructor use.
// Skipping the uses rule loses the deferred refusal of the getter's cast.
func TestFunctionConstructorBareCacheNonGetterWriteStops(test *testing.T) {
	test.Parallel()
	source := functionConstructorBareCacheProgram(
		"const other = objectAllocator.getNodeConstructor();\nNodeConstructor = other;\n",
	)
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	const words = "a cast the runtime can't check"
	if lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), words) {
		test.Fatalf("want a stop holding %q, got %v", words, lowerSourceAsError)
	}
}

// Calling the fill before the let runs hits the binding's temporal dead zone.
// Treating the read as undefined at runtime would construct and print a node.
func TestFunctionConstructorBareCacheDeadZone(test *testing.T) {
	test.Parallel()
	source := functionConstructorBareCacheProgram("")
	const first = "const first = createBaseNode(7);\n"
	source = strings.Replace(source, first, "", 1)
	source = strings.Replace(source, "let NodeConstructor:", first+"let NodeConstructor:", 1)
	path := writeAgreementSource(test, "main.ts", source)
	const words = "ReferenceError: Cannot access 'NodeConstructor' before initialization"
	node := runAgreementNode(test, path)
	if node.code == 0 || len(node.stdout) != 0 || !strings.Contains(string(node.stderr), words) {
		test.Fatalf(
			"source Node: exit %d stdout %q stderr %q, want only the ReferenceError",
			node.code,
			node.stdout,
			node.stderr,
		)
	}

	program := lowerAgreementEntry(test, path)
	generated := filepath.Join(test.TempDir(), "generated.mjs")
	if writeError := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	backend := runAgreementNode(test, generated)
	if backend.code != 70 || len(backend.stdout) != 0 || !strings.Contains(string(backend.stderr), words) {
		test.Fatalf(
			"JavaScript backend: exit %d stdout %q stderr %q, want only the ReferenceError",
			backend.code,
			backend.stdout,
			backend.stderr,
		)
	}
	code, out, errs := brandedNative(test, program)
	if code != 70 || out != "" || !strings.Contains(errs, words) {
		test.Fatalf("native: exit %d stdout %q stderr %q, want only the ReferenceError", code, out, errs)
	}
}
