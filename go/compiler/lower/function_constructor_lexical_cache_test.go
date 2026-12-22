package lower

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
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
func TestFunctionConstructorLexicalCacheAgrees(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, cacheType string }{
		{"bare", lexicalConstructorType},
		{"optional", "(" + lexicalConstructorType + ") | undefined"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			source := functionConstructorLexicalCacheProgram(probe.cacheType, "", "", "objectAllocator")
			program := lowersAndAgreesWithNodeAs(test, source, ".ts")
			code, out, errs := brandedNative(test, program)
			if code != 0 || out != "7 -1 -1\n9\n" {
				test.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and Node's output", code, out, errs)
			}
		})
	}
}

// The generated fill helper closes over exactly the cache it assigns.
// Adding a receiver or getter capture makes its environment too large.
func TestFunctionConstructorLexicalCacheCapturesOnlyCache(test *testing.T) {
	test.Parallel()
	source := functionConstructorLexicalCacheProgram(lexicalConstructorType, "", "", "objectAllocator")
	program, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	if lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
	for _, function := range program.Functions {
		if function.Name != "class_constructor_cache" {
			continue
		}
		if len(function.Body) == 0 {
			test.Fatal("class_constructor_cache has an empty body")
		}
		fill, ok := function.Body[0].(ir.Assign)
		if !ok || !function.Closure || len(function.Environment) != 1 || function.Environment[0] != fill.Local ||
			program.Locals[fill.Local].Global || program.Locals[fill.Local].Name != "NodeConstructor" {
			test.Fatalf("want a closure capturing exactly the lexical cache it fills, got %+v", function)
		}
		return
	}
	test.Fatal("missing class_constructor_cache")
}

// A caller-local receiver needs a capture outside the cache cell.
// Admitting any zero-argument closure call loses this stop.
func TestFunctionConstructorLexicalCacheLocalReceiverStops(test *testing.T) {
	test.Parallel()
	source := functionConstructorLexicalCacheProgram(
		lexicalConstructorType,
		"",
		"    const allocator = objectAllocator;\n",
		"allocator",
	)
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	const words = "needing additional captures"
	if lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), words) {
		test.Fatalf("want a stop holding %q, got %v", words, lowerSourceAsError)
	}
}

// The early call hits the dead zone before the cache's plain declaration runs.
// Treating the read as undefined would construct and print a node.
func TestFunctionConstructorLexicalCacheDeadZone(test *testing.T) {
	test.Parallel()
	source := functionConstructorLexicalCacheProgram(
		lexicalConstructorType,
		"    console.log(String(createBaseNode(7).kind));\n",
		"",
		"objectAllocator",
	)
	node := runAgreementNode(test, writeAgreementSource(test, "main.ts", source))
	const referenceError = "ReferenceError: Cannot access 'NodeConstructor' before initialization"
	if node.code == 0 || len(node.stdout) != 0 || !strings.Contains(string(node.stderr), referenceError) {
		test.Fatalf(
			"source Node: exit %d stdout %q stderr %q, want only the ReferenceError",
			node.code,
			node.stdout,
			node.stderr,
		)
	}
	program, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	if lowerSourceAsError != nil {
		test.Fatalf("early call stopped during lowering: %v", lowerSourceAsError)
	}
	generated := filepath.Join(test.TempDir(), "generated.mjs")
	if writeError := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	backend := runAgreementNode(test, generated)
	if backend.code != 70 || len(backend.stdout) != 0 || !strings.Contains(string(backend.stderr), referenceError) {
		test.Errorf(
			"JavaScript backend: exit %d stdout %q stderr %q, want only the ReferenceError",
			backend.code,
			backend.stdout,
			backend.stderr,
		)
	}
	code, out, errs := brandedNative(test, program)
	if code != 70 || out != "" || !strings.Contains(errs, referenceError) {
		test.Errorf("native: exit %d stdout %q stderr %q, want only the ReferenceError", code, out, errs)
	}
}

// A test of A filled through B news what either getter gave, whether A is set by then or not. Each let holds undefined
// until it's filled (#2fpp499), so both reach the getter's constructor alone.
func TestFunctionConstructorBareCacheCrossedFillsAgree(test *testing.T) {
	test.Parallel()
	source := functionConstructorProgram(functionConstructorHonest, "", "")
	crossedSource := source[:strings.Index(source, "let NodeConstructor:")] +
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
console.log(String(crossed(5).kind));
console.log(String(makeB(9).kind));
console.log(String(makeA(7).kind));
console.log(String(crossed(11).kind));
`
	program := lowersAndAgreesWithNodeAs(test, crossedSource, ".ts")
	code, out, errs := brandedNative(test, program)
	if code != 0 || out != "5\n9\n7\n11\n" {
		test.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and Node's output", code, out, errs)
	}
}

// The loop declares a fresh captured cache in its body on every iteration.
// Hoisting the cache cell out of the loop would reuse the earlier binding.
func TestFunctionConstructorLexicalCacheLoopAgrees(test *testing.T) {
	test.Parallel()
	source := functionConstructorProgram(functionConstructorHonest, "", "")
	loopSource := source[:strings.Index(source, "let NodeConstructor:")] + `function runLoop(): void {
    for (let i = 0; i < 2; i++) {
        let NodeConstructor: ` + lexicalConstructorType + `;
        const make = (kind: number): Nd => new (NodeConstructor || (NodeConstructor = objectAllocator.getNodeConstructor()))(kind, -1, -1);
        const node = make(i + 7);
        console.log(String(node.kind) + ' ' + String(node.pos) + ' ' + String(node.end));
    }
}
runLoop();
`
	program := lowersAndAgreesWithNodeAs(test, loopSource, ".ts")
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
					test.Logf(
						"loop body declares cache %d: Captured=%t Preallocated=%t Uninitialized=%t Value=%T",
						declaration.Local,
						local.Captured,
						local.Preallocated,
						declaration.Uninitialized,
						declaration.Value,
					)
					// Each iteration's cache starts at undefined, never at the value the last one held (#2fpp499).
					_, unset := declaration.Value.(ir.Undefined)
					fresh = local.Captured && !local.Preallocated && !declaration.Uninitialized && unset
				}
				return true
			})
			return true
		})
	}
	code, out, errs := brandedNative(test, program)
	if code != 0 || out != "7 -1 -1\n8 -1 -1\n" {
		test.Errorf("native: exit %d stdout %q stderr %q, want exit 0 and Node's output", code, out, errs)
	}
	if !fresh {
		test.Fatal("want a fresh captured cache declaration in the loop body")
	}
}
