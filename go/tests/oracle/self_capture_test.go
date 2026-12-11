package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// A local function value that captures the variable its own initializer declares (#dv99xzy): the variable
// gets its storage and a readiness cell before the initializer runs, so every program in
// testdata/self_capture lowers and agrees with Node on sanitized native and the JavaScript backend. They hold
// the recursive arrow, tsc's object literal whose methods read the const being declared (moduleNameResolver.ts,
// program.ts, sys.ts), a recursive closure called in a loop, a const per loop iteration, a let reassigned
// after a call, a callback the initializer runs reading a function or a number in its dead zone, a switch
// case's const, and object_fields.a, an object literal of function fields reading the const it initializes
// (statements_small_stopped's capture.a until this lowered it). Mutants (go/compiler/lower/self-capture.mutants.md):
// the stop put back stops every one; the readiness cell starting ready lets number_during_initializer read
// total's zero storage and print 1; declaring a switch binding's cell again stops switch_case.
func TestSelfCaptureAgrees(test *testing.T) {
	test.Parallel()
	directory, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/self_capture"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	entries, readDirectoryError := os.ReadDir(directory)
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		extension := filepath.Ext(entry.Name())
		if extension != ".ts" && extension != ".a" {
			continue
		}
		programs++
		path := filepath.Join(directory, entry.Name())
		test.Run(strings.TrimSuffix(entry.Name(), extension), func(test *testing.T) {
			test.Parallel()
			truth := onNode(test, path)
			if truth.exitCode != 0 || len(truth.stderr) != 0 || len(truth.stdout) == 0 {
				test.Fatalf("Node: %+v", truth)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			sanitized, _ := nativelyUncached(test, program)
			for _, got := range []run{sanitized, onJavaScriptBackend(test, program)} {
				if difference := disagreement(truth, got); difference != "" {
					test.Fatal(difference)
				}
			}
		})
	}
	if programs != 9 {
		test.Fatalf("%d programs in %s, want 9", programs, directory)
	}
}

// selfCaptureFunctionScoped is number_during_initializer.ts with a var, which has no dead zone: the callback reads
// total as undefined, total + 1 is NaN, compute never reaches its catch, and Node prints NaN. A readiness cell would
// throw there and print caught and 5, so a self-capturing var keeps its stop (Lower's must on #dv99xzy). Only an
// assertion var list gets past variables' refusal of var, hence the !.
const selfCaptureFunctionScoped = `function compute(callback: () => number): number | undefined {
    try {
        return callback();
    } catch {
        console.log("caught");
        return 5;
    }
}

function early(): string {
    var total: number = compute(() => total + 1)!;
    return String(total);
}
console.log(early());
`

// A self-capturing var stops at its declaration, with the words it had before #dv99xzy, where Node prints NaN.
// Mutant D (self-capture.mutants.md): the block-scoped test dropped, and it lowers, printing caught and 5.
func TestSelfCaptureVarDeclarationStops(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "var.ts")
	if writeError := os.WriteFile(path, []byte(selfCaptureFunctionScoped), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if truth := onNode(test, path); truth.exitCode != 0 || string(truth.stdout) != "NaN\n" {
		test.Fatalf("Node: %+v", truth)
	}
	_, loweredError := lowered(test, path)
	var notYet *lower.NotYet
	if !errors.As(loweredError, &notYet) ||
		notYet.What != "a function value that captures the variable its own initializer declares" {
		test.Fatalf("want the var stopped at its declaration, got %v", loweredError)
	}
}

// selfCaptureUncaught is callback_during_initializer.ts with nothing catching: the callback reads counter in its
// dead zone, so Node ends on its ReferenceError. It's written to the test's own directory, since a program in
// go/tests/oracle/testdata that ends on an uncaught error would read to the admission delta as a stop.
const selfCaptureUncaught = `function callNow(callback: () => number): () => number {
    console.log(String(callback()));
    return () => 2;
}

function early(): string {
    const counter: () => number = callNow(() => counter());
    return String(counter());
}
console.log(early());
`

// The dead zone's error is Node's own, word for word, natively and on the JavaScript backend: ReferenceError:
// Cannot access 'counter' before initialization.
func TestSelfCaptureDeadZoneIsNodes(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "uncaught.ts")
	if writeError := os.WriteFile(path, []byte(selfCaptureUncaught), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	truth := onNode(test, path)
	if truth.exitCode == 0 || !strings.Contains(string(truth.stderr), "Cannot access 'counter' before initialization") {
		test.Fatalf("Node: %+v", truth)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	sanitized, _ := nativelyUncached(test, program)
	for _, got := range []run{sanitized, onJavaScriptBackend(test, program)} {
		if difference := disagreement(truth, got); difference != "" {
			test.Fatal(difference)
		}
	}
}
