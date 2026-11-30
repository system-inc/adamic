package lower

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
)

const lexicalConstructorType = "new (kind: number, pos: number, end: number) => Nd"

func functionConstructorLexicalCacheProgram(cacheType, beforeLet, afterLet, receiver string) string {
	source := functionConstructorProgram(functionConstructorHonest, "", "")
	start := strings.Index(source, "let NodeConstructor:")
	end := strings.Index(source, "const first =")
	factory := `interface Factory { createBaseNode(kind: number): Nd }
function createBaseNodeFactory(): Factory {
` + beforeLet + "    let NodeConstructor: " + cacheType + `;
` + afterLet + `    return { createBaseNode };
    function createBaseNode(kind: number): Nd {
        return new (NodeConstructor || (NodeConstructor = ` + receiver + `.getNodeConstructor()))(kind, -1, -1);
    }
}
const factory = createBaseNodeFactory();
`
	return source[:start] + factory + strings.ReplaceAll(source[end:], "= createBaseNode(", "= factory.createBaseNode(")
}

// The factory's bare and optional cache types both agree with Node.
// Treating the global getter call as needing captures stops both forms.
func TestFunctionConstructorLexicalCacheAgrees(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct{ name, cacheType string }{
		{"bare", lexicalConstructorType},
		{"optional", "(" + lexicalConstructorType + ") | undefined"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			src := functionConstructorLexicalCacheProgram(probe.cacheType, "", "", "objectAllocator")
			program := lowersAndAgreesWithNodeAs(t, src, ".ts")
			code, out, errs := brandedNative(t, program)
			if code != 0 || out != "7 -1 -1\n9\n" {
				t.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and Node's output", code, out, errs)
			}
		})
	}
}

// The generated fill helper closes over exactly the cache it assigns.
// Adding a receiver or getter capture makes its environment too large.
func TestFunctionConstructorLexicalCacheCapturesOnlyCache(t *testing.T) {
	t.Parallel()
	src := functionConstructorLexicalCacheProgram(lexicalConstructorType, "", "", "objectAllocator")
	program, err := lowerSourceAs(t, src, ".ts")
	if err != nil {
		t.Fatal(err)
	}
	for _, function := range program.Functions {
		if function.Name != "class_constructor_cache" {
			continue
		}
		if len(function.Body) == 0 {
			t.Fatal("class_constructor_cache has an empty body")
		}
		fill, ok := function.Body[0].(ir.Assign)
		if !ok || !function.Closure || len(function.Environment) != 1 || function.Environment[0] != fill.Local ||
			program.Locals[fill.Local].Global || program.Locals[fill.Local].Name != "NodeConstructor" {
			t.Fatalf("want a closure capturing exactly the lexical cache it fills, got %+v", function)
		}
		return
	}
	t.Fatal("missing class_constructor_cache")
}

// A caller-local receiver needs a capture outside the cache cell.
// Admitting any zero-argument closure call loses this stop.
func TestFunctionConstructorLexicalCacheLocalReceiverStops(t *testing.T) {
	t.Parallel()
	src := functionConstructorLexicalCacheProgram(lexicalConstructorType, "", "    const allocator = objectAllocator;\n", "allocator")
	_, err := lowerSourceAs(t, src, ".ts")
	const words = "needing additional captures"
	if err == nil || !strings.Contains(err.Error(), words) {
		t.Fatalf("want a stop holding %q, got %v", words, err)
	}
}

// The early call hits the dead zone before the cache's plain declaration runs.
// Treating the read as undefined would construct and print a node.
func TestFunctionConstructorLexicalCacheDeadZone(t *testing.T) {
	t.Parallel()
	src := functionConstructorLexicalCacheProgram(lexicalConstructorType, "    console.log(String(createBaseNode(7).kind));\n", "", "objectAllocator")
	node := runAgreementNode(t, writeAgreementSource(t, "main.ts", src))
	const referenceError = "ReferenceError: Cannot access 'NodeConstructor' before initialization"
	if node.code == 0 || len(node.stdout) != 0 || !strings.Contains(string(node.stderr), referenceError) {
		t.Fatalf("source Node: exit %d stdout %q stderr %q, want only the ReferenceError", node.code, node.stdout, node.stderr)
	}
	program, err := lowerSourceAs(t, src, ".ts")
	if err != nil {
		t.Fatalf("early call stopped during lowering: %v", err)
	}
	generated := filepath.Join(t.TempDir(), "generated.mjs")
	if err := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); err != nil {
		t.Fatal(err)
	}
	backend := runAgreementNode(t, generated)
	if backend.code != 70 || len(backend.stdout) != 0 || !strings.Contains(string(backend.stderr), referenceError) {
		t.Errorf("JavaScript backend: exit %d stdout %q stderr %q, want only the ReferenceError", backend.code, backend.stdout, backend.stderr)
	}
	code, out, errs := brandedNative(t, program)
	if code != 70 || out != "" || !strings.Contains(errs, referenceError) {
		t.Errorf("native: exit %d stdout %q stderr %q, want only the ReferenceError", code, out, errs)
	}
}

// A test of A filled through B leaves A's constructor reach unknown.
// Weakening the read count to any one own fill lets the crossed new through.
func TestFunctionConstructorBareCacheCrossedFillsStop(t *testing.T) {
	t.Parallel()
	source := functionConstructorProgram(functionConstructorHonest, "", "")
	src := source[:strings.Index(source, "let NodeConstructor:")] +
		"let A: " + lexicalConstructorType + ";\n" +
		"let B: " + lexicalConstructorType + ";\n" +
		`function makeA(kind: number): Nd {
    return new (A || (A = objectAllocator.getNodeConstructor()))(kind, -1, -1);
}
function makeB(kind: number): Nd {
    return new (B || (B = objectAllocator.getNodeConstructor()))(kind, -1, -1);
}
function crossed(kind: number): Nd {
    return new (A || (B = objectAllocator.getNodeConstructor()))(kind, -1, -1);
}
makeA(7);
makeB(9);
crossed(11);
`
	_, err := lowerSourceAs(t, src, ".ts")
	const words = "whose constructor value's reach isn't known"
	if err == nil || !strings.Contains(err.Error(), words) {
		t.Fatalf("want a stop holding %q, got %v", words, err)
	}
}

// The loop declares a fresh captured cache in its body on every iteration.
// Hoisting the cache cell out of the loop would reuse the earlier binding.
func TestFunctionConstructorLexicalCacheLoopAgrees(t *testing.T) {
	t.Parallel()
	source := functionConstructorProgram(functionConstructorHonest, "", "")
	src := source[:strings.Index(source, "let NodeConstructor:")] + `function runLoop(): void {
    for (let i = 0; i < 2; i++) {
        let NodeConstructor: ` + lexicalConstructorType + `;
        const make = (kind: number): Nd => new (NodeConstructor || (NodeConstructor = objectAllocator.getNodeConstructor()))(kind, -1, -1);
        const node = make(i + 7);
        console.log(String(node.kind) + ' ' + String(node.pos) + ' ' + String(node.end));
    }
}
runLoop();
`
	program := lowersAndAgreesWithNodeAs(t, src, ".ts")
	fresh := false
	for _, function := range program.Functions {
		if function.Name != "runLoop" {
			continue
		}
		walk(function.Body, func(node any) bool {
			loop, ok := node.(ir.Loop)
			if !ok {
				return true
			}
			walk(loop.Body, func(node any) bool {
				declaration, ok := node.(ir.Declare)
				if ok && program.Locals[declaration.Local].Name == "NodeConstructor" {
					local := program.Locals[declaration.Local]
					t.Logf("loop body declares cache %d: Captured=%t Preallocated=%t Uninitialized=%t Value=%T",
						declaration.Local, local.Captured, local.Preallocated, declaration.Uninitialized, declaration.Value)
					fresh = local.Captured && !local.Preallocated && !declaration.Uninitialized && declaration.Value == nil
				}
				return true
			})
			return true
		})
	}
	code, out, errs := brandedNative(t, program)
	if code != 0 || out != "7 -1 -1\n8 -1 -1\n" {
		t.Errorf("native: exit %d stdout %q stderr %q, want exit 0 and Node's output", code, out, errs)
	}
	if !fresh {
		t.Fatal("want a fresh captured cache declaration in the loop body")
	}
}
