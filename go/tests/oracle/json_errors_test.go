package oracle

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// Swapping realpath key order or dropping its entry reds realpath/sanitized, realpath/release and realpath/counted.
// Stopping on an ordinary message byte reds the message write rows.
var jsonErrorAgrees = []string{
	"plain",
	"library_type",
	"watch",
	"realpath",
	"process_code",
	"path_code",
	"message_direct",
	"message_view",
	"message_logical",
	"message_coded",
}
var jsonErrorWrites = []string{"direct", "view", "logical", "message_absent"}

const jsonErrorRoot = "go/tests/oracle/testdata/json_errors/"
const jsonErrorWritten = "adamic: panic: " + ir.JsonErrorWriteStop + "\n"

func init() {
	for _, name := range jsonErrorAgrees {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{jsonErrorRoot + name + ".a", true, false})
	}
	// Runtime stops stay outside the ordinary differential fixtures, but their counts are measured too.
	for _, name := range jsonErrorWrites {
		path := jsonErrorRoot + name + ".a"
		countFixtureSources[path] = path
		additionalFixtureCounts = append(additionalFixtureCounts, countCase{
			path,
			func(test *testing.T) (string, func() string) { return counted(test, path, false, nil, false, false) },
		})
	}
}

// Each complete allocation is held to Node on every existing backend (#z4a9p9e).
func TestJsonErrorsAgreeWithNode(test *testing.T) {
	test.Parallel()
	for _, name := range jsonErrorAgrees {
		for backend := 0; backend < 5; backend++ {
			test.Run(name+
				"/"+
				[]string{"sanitized", "release", "javascript", "wasm32", "counted"}[backend], func(test *testing.T) {
				test.Parallel()
				fixture := jsonErrorRoot + name + ".a"
				// A wasm32 target refusal (watch.a's fs.watch) is held to its row in wasiRefusedFixtures, as
				// the wasm32 families hold it, so a fixture that starts building fails here too.
				if _, refused := wasiRefusedFixtures[fixture]; refused && backend == 3 {
					if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
						test.Skip("set ADAMIC_ORACLE_WASI=1")
					}
					program, loweredError := lowered(test, filepath.Join(repository, fixture))
					if loweredError != nil {
						test.Fatal(loweredError)
					}
					assertWasiRefusal(
						test,
						fixture,
						buildWasi(test, native.C(program), filepath.Join(test.TempDir(), "program.wasm")),
						wasiRefusedFixtures,
					)
					return
				}
				fixtureAgreesOnBackend(test, fixture, backend)
			})
		}
	}
}

// Both backends stop on a newly enumerable name or absent message, after Node's first bytes.
// Dropping the JavaScript check reds its four rows. Dropping either native check reds its rows:
// name reds direct, view and logical; #message reds message_absent.
func TestJsonErrorsWrittenAfterConstruction(test *testing.T) {
	test.Parallel()
	for _, name := range jsonErrorWrites {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, jsonErrorRoot+name+".a"))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			truth := onNode(test, path)
			text := "{\"name\":\"Changed\"}\n"
			if name == "message_absent" {
				text = "{\"message\":\"y\"}\n"
			}
			if why := disagreement(run{stdout: []byte(text)}, truth); why != "" {
				test.Fatalf("Node: %s: exit %d stdout %q stderr %q", why, truth.exitCode, truth.stdout, truth.stderr)
			}
			for _, backend := range []string{"sanitized", "release", "javascript", "counted", "wasm32"} {
				test.Run(backend, func(test *testing.T) {
					test.Parallel()
					var got run
					switch backend {
					case "sanitized":
						got, _ = natively(test, program)
					case "release":
						got = released(test, program)
					case "javascript":
						got = onJavaScriptBackend(test, program)
					case "counted":
						binary := filepath.Join(test.TempDir(), "counted")
						if buildError := native.Build(
							native.C(program),
							binary,
							native_runtime.Options{Count: true},
						); buildError != nil {
							test.Fatal(buildError)
						}
						got = execute(test, binary)
						// The counter's diagnostic footer is instrumentation, not the program's stderr.
						if !countsLine.Match(got.stderr) {
							test.Fatalf("counted stop has no counts: %q", got.stderr)
						}
						got.stderr = countsLine.ReplaceAll(got.stderr, nil)
					case "wasm32":
						if os.Getenv("ADAMIC_TEST_WASI") != "1" || os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
							test.Skip("wasm oracle is not enabled")
						}
						got = onWasi(test, native.C(program))
					}
					want := run{stderr: []byte(jsonErrorWritten), exitCode: 70}
					if why := disagreement(want, got); why != "" {
						test.Fatalf("%s: exit %d stdout %q stderr %q", why, got.exitCode, got.stdout, got.stderr)
					}
					if !bytes.HasPrefix(truth.stdout, got.stdout) || len(truth.stdout) == len(got.stdout) {
						test.Fatal("stop stdout is not Node's strict first bytes")
					}
				})
			}
		})
	}
}
