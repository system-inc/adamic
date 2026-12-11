package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

func TestMapNullableMixedValues(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name    string
		counted bool
		boxes   int
	}{
		{"mixed", false, 0},
		{"scalars", false, 0},
		{"constructor", false, 0},
		{"copy", false, 0},
		{"nullable_array", false, 0},
		{"self_link", true, 0},
		{"array_self_link", true, 0},
		{"find_self_link", true, 2},
		{"find_constructor_link", true, 2},
		{"find_array_link", true, 4},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path := nullableMapFixture(test, probe.name)
			want := nullableMapNode(test, path)
			if want.exitCode != 0 || len(want.stderr) != 0 || len(want.stdout) == 0 {
				test.Fatalf("Node: exit %d, stdout %q, stderr %q", want.exitCode, want.stdout, want.stderr)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("lowering: %v; Node stdout %q", loweredError, want.stdout)
			}
			if probe.boxes > 0 {
				test.Run("boxed-road", func(test *testing.T) {
					test.Parallel()
					boxes := 0
					for _, function := range program.Functions {
						if function.Name == "nullable_object_to_union" {
							boxes++
						}
					}
					if boxes != probe.boxes {
						test.Fatalf("got %d nullable_object_to_union helpers, want %d", boxes, probe.boxes)
					}
				})
			}
			test.Run("agreement", func(test *testing.T) {
				test.Parallel()
				jsPath := filepath.Join(test.TempDir(), "program.mjs")
				if writeError := os.WriteFile(
					jsPath,
					[]byte(javascript.JavaScript(program)),
					0o600,
				); writeError != nil {
					test.Fatal(writeError)
				}
				js, release := nullableMapNode(test, jsPath), releasedUncached(test, program)
				test.Logf(
					"Node stdout %q; JavaScript stdout %q; native stdout %q",
					want.stdout,
					js.stdout,
					release.stdout,
				)
				if diff := disagreement(want, js); diff != "" {
					test.Errorf("JavaScript versus Node: %s; exit %d stderr %q", diff, js.exitCode, js.stderr)
				}
				if diff := disagreement(want, release); diff != "" {
					test.Errorf(
						"release native versus Node: %s; exit %d stderr %q",
						diff,
						release.exitCode,
						release.stderr,
					)
				}
			})
			if probe.counted {
				test.Run("counts", func(test *testing.T) {
					test.Parallel()
					checkNullableMapCounts(test, program, want)
				})
			}
		})
	}
}

func checkNullableMapCounts(test *testing.T, program *ir.Program, want run) {
	test.Helper()
	binary := filepath.Join(test.TempDir(), "counted")
	if buildError := native.Build(native.C(program), binary, native_runtime.Options{Count: true}); buildError != nil {
		test.Fatal(buildError)
	}
	actual := execute(test, binary)
	counts := leak_check.CountsLine.FindSubmatch(actual.stderr)
	test.Logf("counted native: exit %d stdout %q stderr:\n%s", actual.exitCode, actual.stdout, actual.stderr)
	if len(program.GraphTypes) == 0 {
		test.Error("the cycle must be owned by a graph region")
	}
	if actual.exitCode != want.exitCode || string(actual.stdout) != string(want.stdout) {
		test.Errorf(
			"counted native disagrees with Node: exit %d stdout %q; Node exit %d stdout %q",
			actual.exitCode,
			actual.stdout,
			want.exitCode,
			want.stdout,
		)
	}
	if counts == nil || string(counts[1]) != string(counts[2]) || string(counts[6]) != "0" {
		test.Error("want allocations equal to frees and zero values in regions")
	}
	if !test.Failed() {
		checkGraphAdmissionCounts(test, program, want)
	}
}

// The shared gate builds a sanitizer archive while constructing its cache key.
// Use the plain Node oracle directly for these fixtures.
func nullableMapNode(test *testing.T, path string) run {
	test.Helper()
	return execute(
		test,
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "go", "tests", "oracle", "node", "node.mjs"),
		path,
	)
}

func TestMapNullableMixedUnownedCycle(test *testing.T) {
	test.Parallel()
	path := nullableMapFixture(test, "unowned_cycle")
	truth := onNode(test, path)
	if truth.exitCode != 0 || string(truth.stdout) != "a\n" || len(truth.stderr) != 0 {
		test.Fatalf("Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
	}
	_, loweredError := lowered(test, path)
	var notYet *lower.NotYet
	if !errors.As(loweredError, &notYet) || !strings.Contains(notYet.What, "a record written into a graph slot") {
		test.Fatalf("want the refusal for a record outside graph ownership, got %v", loweredError)
	}
	test.Log(loweredError)
}

func TestMapNullableMixedBoxedRecordControl(test *testing.T) {
	test.Parallel()
	path := nullableMapFixture(test, "boxed_record_control")
	truth := nullableMapNode(test, path)
	if truth.exitCode != 0 || string(truth.stdout) != "record present\n" || len(truth.stderr) != 0 {
		test.Fatalf("Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
	}
	_, loweredError := lowered(test, path)
	var notYet *lower.NotYet
	if !errors.As(loweredError, &notYet) || !strings.Contains(notYet.What, "a record written into a graph slot") {
		test.Fatalf("want the refusal for a record outside graph ownership, got %v", loweredError)
	}
	test.Log(loweredError)
}

func nullableMapFixture(test *testing.T, name string) string {
	test.Helper()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/map_nullable_mixed_values", name+".ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return path
}
