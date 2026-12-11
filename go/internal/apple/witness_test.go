//go:build darwin

// Package apple holds Adamic's programs that call Apple's frameworks to account. Node can't run
// AppKit, so these answer to a witness instead (go/internal/apple/README.md): each testdata/<name>.a has a
// testdata/<name>.m that makes the same calls in Objective-C and prints the same lines, compiled by
// Apple's own toolchain, independent of everything Adamic's compiler does.
package apple

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// served is what the test's server serves, by path, for the programs that fetch: a stack, the
// supplements app's list (with a field its type doesn't name), and the list drifted from its type.
var served = map[string]string{
	"/stack.json":       `[{"identifier":"magnesium","name":"Magnesium","milligrams":200,"timing":"Evening"},{"identifier":"vitamin-d","name":"Vitamin D","milligrams":0.05,"timing":"Morning"}]`,
	"/supplements.json": `[{"name":"Creatine","dose":"5 g","symbol":"bolt.fill","timing":"Morning","brand":"dropped"},{"name":"Vitamin D","dose":"2000 IU","symbol":"sun.max.fill","timing":"Morning"},{"name":"Magnesium","dose":"400 mg","symbol":"moon.fill","timing":"Evening"}]`,
	"/drifted.json":     `[{"name":"Creatine","dose":"5 g","symbol":"bolt.fill","timing":"Noon"}]`,
}

// TestProgramsAgreeWithTheirWitnesses builds each program and its witness under the address and
// undefined-behavior sanitizers, and holds the program to the witness: the same stdout, byte for
// byte, and exit 0 for both. Then the memory both runtimes share, from a counted build: Adamic's heap
// must free every value it allocated, an action's closure included once Apple lets go of it, and the
// conversions must let go of every Objective-C reference they made.
//
// macOS's leaks tool isn't one of the checks: inside an AppKit process it reports nothing for an
// object leaked on purpose (an NSString retained twice and dropped, in Objective-C as in Adamic),
// though it finds the same leak in a program that only uses Foundation. A check that can't fail
// proves nothing, so the counts hold the line instead.
func TestProgramsAgreeWithTheirWitnesses(test *testing.T) {
	test.Parallel()
	platform, resolveError := native_runtime.ResolveTarget(native_runtime.Options{})
	if resolveError != nil {
		test.Fatal(resolveError)
	}
	// Every program and witness is given the address of a server of the test's own as its first
	// argument; those that don't fetch ignore it.
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, found := served[request.URL.Path]
		if !found {
			http.NotFound(writer, request)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		// Ignored: a body that doesn't land reaches the program cut short, and its output then disagrees with
		// its witness's, which the test already holds it to.
		writer.Write([]byte(body))
	}))
	test.Cleanup(server.Close)
	address := server.URL
	programs, globError := filepath.Glob(filepath.Join("testdata", "*.a"))
	if globError != nil {
		test.Fatal(globError)
	}
	if len(programs) == 0 {
		test.Fatal("no programs in testdata: the test would pass without checking anything")
	}
	for _, program := range programs {
		name := strings.TrimSuffix(filepath.Base(program), ".a")
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			// The witness is Objective-C, or Swift where the API is Swift's only (SwiftUI).
			witnessSource := strings.TrimSuffix(program, ".a") + ".m"
			if _, statError := os.Stat(witnessSource); statError != nil {
				witnessSource = strings.TrimSuffix(program, ".a") + ".swift"
			}
			if _, statError := os.Stat(witnessSource); statError != nil {
				test.Fatalf(
					"%s has no witness: write %s.m or .swift, the same calls in Objective-C or Swift",
					program,
					strings.TrimSuffix(program, ".a"),
				)
			}
			directory := test.TempDir()

			witness := filepath.Join(directory, "witness")
			if strings.HasSuffix(witnessSource, ".swift") {
				compile(test, "xcrun", "swiftc", "-O", "-sanitize=address", witnessSource, "-o", witness)
			} else {
				compile(
					test,
					"clang",
					"--target="+platform.Target,
					"-fobjc-arc",
					"-fsanitize=address,undefined",
					"-fno-sanitize-recover=all",
					"-g",
					"-Wall",
					"-Werror",
					witnessSource,
					"-framework",
					"AppKit",
					"-o",
					witness,
				)
			}
			expected := run(test, witness, address)

			sanitized := filepath.Join(directory, "sanitized")
			build(test, program, sanitized, native_runtime.Options{Sanitize: true})
			if observed := run(test, sanitized, address); !bytes.Equal(observed, expected) {
				test.Fatalf("%s disagrees with its witness\nwitness:\n%s\nadamic:\n%s", program, expected, observed)
			}

			counted := filepath.Join(directory, "counted")
			build(test, program, counted, native_runtime.Options{Count: true})
			allocations, frees, owed := counts(test, counted, address)
			if allocations != frees {
				test.Errorf("%s allocated %d values and freed %d", program, allocations, frees)
			}
			if owed != 0 {
				test.Errorf("%s's conversions owe %d Objective-C references they never let go of", program, owed)
			}
		})
	}
}

func build(test *testing.T, path string, output string, options native_runtime.Options) {
	test.Helper()
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	lowered, lowerError := lower.Lower(context.Background(), program)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	if !native.UsesApple(lowered) {
		test.Fatalf("%s makes no Apple call: it's in the wrong place", path)
	}
	if buildAppleError := native.BuildApple(native.C(lowered), output, options); buildAppleError != nil {
		test.Fatal(buildAppleError)
	}
}

func compile(test *testing.T, command string, arguments ...string) {
	test.Helper()
	combined, combinedOutputError := exec.Command(command, arguments...).CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("%s: %v\n%s", command, combinedOutputError, combined)
	}
}

// run runs a binary and returns its stdout, failing on any exit but 0 or anything on stderr.
func run(test *testing.T, binary string, arguments ...string) []byte {
	test.Helper()
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command := exec.Command(binary, arguments...)
	command.Stdout, command.Stderr = &stdout, &stderr
	if runError := command.Run(); runError != nil || stderr.Len() > 0 {
		test.Fatalf("%s: %v\nstderr:\n%s", filepath.Base(binary), runError, stderr.Bytes())
	}
	return stdout.Bytes()
}

var (
	countsLine = regexp.MustCompile(`adamic: counts: allocations (\d+) frees (\d+)`)
	owedLine   = regexp.MustCompile(`adamic: apple: owed (-?\d+)`)
)

// counts runs a counted build and reads what it allocated and freed, and what Objective-C references
// its conversions still owe.
func counts(test *testing.T, binary string, arguments ...string) (int, int, int) {
	test.Helper()
	var stderr bytes.Buffer
	command := exec.Command(binary, arguments...)
	command.Stderr = &stderr
	if runError := command.Run(); runError != nil {
		test.Fatalf("%s: %v\n%s", filepath.Base(binary), runError, stderr.Bytes())
	}
	match := countsLine.FindSubmatch(stderr.Bytes())
	if match == nil {
		test.Fatalf("a counted build wrote no counts:\n%s", stderr.Bytes())
	}
	owedMatch := owedLine.FindSubmatch(stderr.Bytes())
	if owedMatch == nil {
		test.Fatalf("a counted build wrote nothing about what its conversions owe:\n%s", stderr.Bytes())
	}
	number := func(text []byte) int {
		value, atoiError := strconv.Atoi(string(text))
		if atoiError != nil {
			test.Fatalf("a counted build wrote a count that isn't a number, %q: %v", text, atoiError)
		}
		return value
	}
	return number(match[1]), number(match[2]), number(owedMatch[1])
}

// leakedType is a leaked block in leaks' tree: <NSArray 0x7965044840>, or <malloc in f 0x...>.
