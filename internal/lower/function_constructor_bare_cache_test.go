package lower

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/javascript"
)

func functionConstructorBareCacheProgram(tail string) string {
	return strings.Replace(functionConstructorProgram(functionConstructorHonest, "", tail),
		"(new (kind: number, pos: number, end: number) => Nd) | undefined",
		"new (kind: number, pos: number, end: number) => Nd", 1)
}

// A module let with no initializer works through its own getter fill.
// Leaving its nil source unknown refuses the first new.
func TestFunctionConstructorBareCacheModuleAgrees(t *testing.T) {
	t.Parallel()
	for _, operator := range []string{"||", "??"} {
		t.Run(operator, func(t *testing.T) {
			t.Parallel()
			src := strings.Replace(functionConstructorBareCacheProgram(""), "NodeConstructor ||", "NodeConstructor "+operator, 1)
			program := lowersAndAgreesWithNodeAs(t, src, ".ts")
			code, out, errs := brandedNative(t, program)
			if code != 0 || out != "7 -1 -1\n9\n" {
				t.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and Node's output", code, out, errs)
			}
		})
	}
}

// The same fill works inside an arrow member of a typed factory literal.
// Checking only direct function bodies for the fill refuses this parser shape.
func TestFunctionConstructorBareCacheLiteralArrowsAgree(t *testing.T) {
	t.Parallel()
	src := strings.Replace(functionConstructorBareCacheProgram(""),
		"function createBaseNode(kind: number): Nd {\n    return new (NodeConstructor || (NodeConstructor = objectAllocator.getNodeConstructor()))(kind, -1, -1);\n}\n",
		"interface Factory { createBaseNode(kind: number): Nd }\n"+
			"const factory: Factory = { createBaseNode: kind => new (NodeConstructor || (NodeConstructor = objectAllocator.getNodeConstructor()))(kind, -1, -1) };\n", 1)
	src = strings.ReplaceAll(src, "= createBaseNode(", "= factory.createBaseNode(")
	program := lowersAndAgreesWithNodeAs(t, src, ".ts")
	code, out, errs := brandedNative(t, program)
	if code != 0 || out != "7 -1 -1\n9\n" {
		t.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and Node's output", code, out, errs)
	}
}

// A raw new reads the cache outside its fill test and keeps the reach stop.
// Replacing every cache's nil source lets the raw new through.
func TestFunctionConstructorBareCacheRawNewStops(t *testing.T) {
	t.Parallel()
	src := functionConstructorBareCacheProgram("function rawNew(): Nd { return new NodeConstructor(1, 2, 3); }\nrawNew();\n")
	_, err := lowerSourceAs(t, src, ".ts")
	const words = "whose constructor value's reach isn't known"
	if err == nil || !strings.Contains(err.Error(), words) {
		t.Fatalf("want a stop holding %q, got %v", words, err)
	}
}

// A second write from another cache reads its value outside a constructor use.
// Skipping the uses rule loses the deferred refusal of the getter's cast.
func TestFunctionConstructorBareCacheNonGetterWriteStops(t *testing.T) {
	t.Parallel()
	src := functionConstructorBareCacheProgram("const other = objectAllocator.getNodeConstructor();\nNodeConstructor = other;\n")
	_, err := lowerSourceAs(t, src, ".ts")
	const words = "a cast the runtime can't check"
	if err == nil || !strings.Contains(err.Error(), words) {
		t.Fatalf("want a stop holding %q, got %v", words, err)
	}
}

// Calling the fill before the let runs hits the binding's temporal dead zone.
// Treating the read as undefined at runtime would construct and print a node.
func TestFunctionConstructorBareCacheDeadZone(t *testing.T) {
	t.Parallel()
	src := functionConstructorBareCacheProgram("")
	const first = "const first = createBaseNode(7);\n"
	src = strings.Replace(src, first, "", 1)
	src = strings.Replace(src, "let NodeConstructor:", first+"let NodeConstructor:", 1)
	path := writeAgreementSource(t, "main.ts", src)
	const words = "ReferenceError: Cannot access 'NodeConstructor' before initialization"
	node := runAgreementNode(t, path)
	if node.code == 0 || len(node.stdout) != 0 || !strings.Contains(string(node.stderr), words) {
		t.Fatalf("source Node: exit %d stdout %q stderr %q, want only the ReferenceError", node.code, node.stdout, node.stderr)
	}

	program := lowerAgreementEntry(t, path)
	generated := filepath.Join(t.TempDir(), "generated.mjs")
	if err := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); err != nil {
		t.Fatal(err)
	}
	backend := runAgreementNode(t, generated)
	if backend.code != 70 || len(backend.stdout) != 0 || !strings.Contains(string(backend.stderr), words) {
		t.Fatalf("JavaScript backend: exit %d stdout %q stderr %q, want only the ReferenceError", backend.code, backend.stdout, backend.stderr)
	}
	code, out, errs := brandedNative(t, program)
	if code != 70 || out != "" || !strings.Contains(errs, words) {
		t.Fatalf("native: exit %d stdout %q stderr %q, want only the ReferenceError", code, out, errs)
	}
}
