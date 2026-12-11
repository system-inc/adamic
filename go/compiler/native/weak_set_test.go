package native_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

// weakSetFreedKeys adds a key made in a call to a WeakSet that outlives it, ten times: each key is freed
// when its call returns, while the set still holds an entry for it, so the runtime's forget must take the
// entry out (weak.c) and nothing is left for the set to let go of at the end.
const weakSetFreedKeys = `const seen = new WeakSet<{ round: number }>();
function visit(round: number): boolean {
	const key = { round };
	seen.add(key);
	return seen.has(key);
}
let held = 0;
for (let round = 0; round < 10; round++) {
	if (visit(round)) held++;
}
console.log(String(held));
`

// strongKey is the mutant that keeps the key alive: add retains the key itself as well as its handle,
// which no release ever balances.
var strongKey = regexp.MustCompile(
	`adamic_weak_map_store\(([^;]*?), adamic_weak_key\(([^;]*?)\), \(adamic_value\)\{0\}\);`,
)

// A WeakSet keyed by objects a call makes and frees, lowered from the program, under ASan (with the
// size-class allocator on and off) and the counted build: each key's entry goes when the key is freed,
// so the counted build balances its allocations and frees and its weak entries line says none is live at
// exit and one at most at once, and ASan sees no use after free. Mutant: add retains the key strongly,
// red here as an unbalanced count, the ten keys never freed (#hcgy751).
func TestWeakSetFreedKeyLeavesNoEntry(test *testing.T) {
	test.Parallel()
	code := weakSetC(test, weakSetFreedKeys)
	for _, build := range []struct {
		name    string
		options native_runtime.Options
	}{
		{"sanitized", native_runtime.Options{Sanitize: true}},
		{"slabs", native_runtime.Options{Sanitize: true, Slabs: true}},
		{"counted", native_runtime.Options{Sanitize: true, Count: true}},
		{"plain counted", native_runtime.Options{Count: true}},
	} {
		test.Run(build.name, func(test *testing.T) {
			test.Parallel()
			result := weakSetRun(test, code, build.options)
			if result.ExitCode != 0 || string(result.Stdout) != "10\n" {
				test.Fatalf("exit %d, stdout %q, want 10\n%s", result.ExitCode, result.Stdout, result.Stderr)
			}
			if !build.options.Count {
				return
			}
			if report := leak_check.Unbalanced(result); report != "" {
				test.Fatal(report)
			}
			if match := weakEntriesLine.FindSubmatch(
				result.Stderr,
			); match == nil || string(match[1]) != "0" || string(match[2]) != "1" {
				test.Fatalf("want the weak entries line to say none live and a peak of one\n%s", result.Stderr)
			}
		})
	}
	test.Run("strong key mutant", func(test *testing.T) {
		test.Parallel()
		if len(strongKey.FindAllStringIndex(code, -1)) != 1 {
			test.Fatalf("the mutant's pattern matches %d stores, want 1", len(strongKey.FindAllStringIndex(code, -1)))
		}
		mutant := strongKey.ReplaceAllString(
			code,
			"adamic_retain($2); adamic_weak_map_store($1, adamic_weak_key($2), (adamic_value){0});",
		)
		result := weakSetRun(test, mutant, native_runtime.Options{Count: true})
		// The keys outlive their calls, so every entry lives until the set goes at exit (a peak of ten), and
		// the keys the mutant retained are never freed: the counted build's balance is what goes red.
		report := leak_check.Unbalanced(result)
		if report == "" {
			test.Fatalf("the strong key mutant survived: the counted build balanced\n%s", result.Stderr)
		}
		test.Logf("mutant caught: %s (%s)", report, weakEntriesLine.Find(result.Stderr))
	})
}

// weak_set.a's module initializer is long enough to be cut into chunks, and a WeakSet temporary made in
// one chunk is read in the next, so it's lifted into the module wrapper and passed by address: the chunker
// must know adamic_weak_map as a local's C type (emitter_outline.go's initializerType), or the C names a temporary
// its chunk never declared and clang refuses it. Mutant: adamic_weak_map left out of initializerType, and
// the build fails here with an undeclared identifier (#hcgy751, as J-am7p7q7's counted build did).
func TestWeakSetCrossesInitializerChunks(test *testing.T) {
	test.Parallel()
	source, readError := os.ReadFile(filepath.Join("..", "..", "tests", "oracle", "testdata", "weak_set.a"))
	if readError != nil {
		test.Fatal(readError)
	}
	code := weakSetC(test, string(source))
	if !regexp.MustCompile(`static void adamic_initialize_chunk\w*\([^)]*adamic_weak_map \* \*`).MatchString(code) {
		test.Fatal("no initializer chunk takes a WeakSet temporary by address: the pin no longer reaches the split")
	}
	for _, options := range []native_runtime.Options{{Sanitize: true}, {Count: true}} {
		result := weakSetRun(test, code, options)
		if result.ExitCode != 0 || !strings.Contains(string(result.Stdout), "visit 3 false true false true") {
			test.Fatalf("%+v: exit %d, stdout %q\n%s", options, result.ExitCode, result.Stdout, result.Stderr)
		}
	}
}

// weakSetC is the C a program lowers to.
func weakSetC(test *testing.T, source string) string {
	test.Helper()
	path := filepath.Join(test.TempDir(), "main.a")
	if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	checked, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	program, lowerWithOptionsError := lower.LowerWithOptions(context.Background(), checked, lower.Options{})
	if lowerWithOptionsError != nil {
		test.Fatal(lowerWithOptionsError)
	}
	return native.C(program)
}

// weakSetRun builds code with options and runs it.
func weakSetRun(test *testing.T, code string, options native_runtime.Options) leak_check.Run {
	test.Helper()
	binary := filepath.Join(test.TempDir(), "program")
	if buildError := native.Build(code, binary, options); buildError != nil {
		test.Fatal(buildError)
	}
	command := exec.Command(binary)
	command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=0", "UBSAN_OPTIONS=halt_on_error=1")
	var stdout strings.Builder
	var stderr strings.Builder
	command.Stdout, command.Stderr = &stdout, &stderr
	runError := command.Run()
	exit := 0
	if runError != nil {
		exit = -1
		if command.ProcessState != nil {
			exit = command.ProcessState.ExitCode()
		}
	}
	return leak_check.Run{Stdout: []byte(stdout.String()), Stderr: []byte(stderr.String()), ExitCode: exit}
}
