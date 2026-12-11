package oracle

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

var methodBindFixtures = []string{
	"method_bind.a",
	"method_bind_lifetime.a",
	"bind_cycle_fixed_arrow.a",
	"bind_cycle_fixed_bound.a",
	"bind_cycle_host_arrow.a",
	"bind_cycle_host_bound.a",
	"bind_cycle_cache_arrow.a",
	"bind_cycle_cache_bound.a",
}

func init() {
	for _, name := range methodBindFixtures {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{"go/tests/oracle/testdata/" + name, true, false})
	}
	fixtures = append(fixtures, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/function_bind.a", true, false})
}

// Runs the new witness only; the family registration also holds it in every ordinary lane.
// Ruling: Adamic.md#functions.bind-parameter-count.
func TestFunctionBind(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/function_bind.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	truth := onNode(test, path)
	backend := onJavaScriptBackend(test, program)
	if diff := disagreement(truth, backend); diff != "" {
		test.Fatalf(
			"javascript: %s; Node stdout %q stderr %q exit %d; backend stdout %q stderr %q exit %d",
			diff,
			truth.stdout,
			truth.stderr,
			truth.exitCode,
			backend.stdout,
			backend.stderr,
			backend.exitCode,
		)
	}
	actual, leaked, comparable := nativelyCheckingLeaks(test, program, true)
	if leaked != "" {
		test.Fatalf("leaks: %s", leaked)
	}
	if comparable {
		if diff := disagreement(truth, actual); diff != "" {
			test.Fatalf("native: %s", diff)
		}
	}
}

func TestFunctionBindRefusals(test *testing.T) {
	test.Parallel()
	for name, reason := range map[string]string{
		"this_widening":     "this outside a method",
		"inherited_library": "bind of an inherited library function",
		"name":              "a bound function's name",
		"rebind":            "bind of a bound function",
		"new":               "new on a bound function",
		"dynamic_length":    "dynamic function descriptors",
		"dynamic_name":      "dynamic function descriptors",
		"dynamic_bind":      "dynamic function descriptors",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/bind_refused/"+name+".a"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			_, loweredError := lowered(test, path)
			if loweredError == nil || !strings.Contains(loweredError.Error(), reason) {
				test.Fatalf("want %q, got %v", reason, loweredError)
			}
		})
	}
	test.Run("opaque_metadata", func(test *testing.T) {
		test.Parallel()
		path, absolutePathError := filepath.Abs(
			filepath.Join(repository, "go/tests/oracle/testdata/bind_refused/opaque_metadata.ts"),
		)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		_, loweredError := lowered(test, path)
		if loweredError == nil ||
			!strings.Contains(loweredError.Error(), "a dynamic-shape object in a graph program") ||
			!strings.Contains(loweredError.Error(), "opaque_metadata.ts:7:") {
			test.Fatalf("want the existing graph/dynamic refusal at its source read, got %v", loweredError)
		}
	})
}

func TestFunctionBindWasi(test *testing.T) {
	test.Parallel()
	for index, fixture := range fixtures {
		if fixture.path == "go/tests/oracle/testdata/function_bind.a" {
			runWasiFixtures(test, []int{index}, nil)
			return
		}
	}
	test.Fatal("bind witness missing from oracle fixtures")
}

// Ruling: Adamic.md#memory.graph-seed-writes.
func TestMethodBind(test *testing.T) {
	test.Parallel()
	for _, name := range methodBindFixtures {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/"+name))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			truth := onNode(test, path)
			backend := onJavaScriptBackend(test, program)
			if diff := disagreement(truth, backend); diff != "" {
				test.Fatalf(
					"javascript %s: Node %q (%s), backend %q (%s)",
					diff,
					truth.stdout,
					truth.stderr,
					backend.stdout,
					backend.stderr,
				)
			}
			actual, leaked, comparable := nativelyCheckingLeaks(test, program, true)
			if leaked != "" {
				test.Fatalf("leaks: %s", leaked)
			}
			if comparable {
				if diff := disagreement(truth, actual); diff != "" {
					test.Fatalf("native %s: Node %q, native %q (%s)", diff, truth.stdout, actual.stdout, actual.stderr)
				}
			}
			if actual := released(test, program); disagreement(truth, actual) != "" {
				test.Fatalf("release native differs: %q (%s)", actual.stdout, actual.stderr)
			}
		})
	}
}

func TestMethodBindWasi(test *testing.T) {
	test.Parallel()
	rows := []int{}
	for index, fixture := range fixtures {
		for _, name := range methodBindFixtures {
			if fixture.path == "go/tests/oracle/testdata/"+name {
				rows = append(rows, index)
			}
		}
	}
	runWasiFixtures(test, rows, nil)
}

func TestMethodBindRefusals(test *testing.T) {
	test.Parallel()
	for name, reason := range map[string]string{
		"different_receiver": "method bind with a different receiver",
		"call_receiver":      "bind with a call as its method receiver",
		"detached":           "unbound-method",
		"getter_path":        "bind through a receiver path",
		"path":               "bind through a receiver path",
		"getter":             "bind of a getter-backed method value",
		"assigned_receiver":  "method bind whose receiver h isn't a const or a parameter the function never assigns (a parameter the function assigns)",
		"method_write":       "unbound-method",
		"index_receiver":     "bind through an indexed receiver",
		"optional_tail":      "a call through ?.",
		"async_fixed":        "suspension inside method binding operands",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/bind_refused/"+name+".a"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			_, loweredError := lowered(test, path)
			if loweredError == nil || !strings.Contains(loweredError.Error(), reason) {
				test.Fatalf("want %q, got %v", reason, loweredError)
			}
		})
	}
}

func TestMethodBindCheckedReceiver(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/bind_refused/checked_receiver.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	_, loweredError := lowered(test, path)
	if loweredError == nil || !strings.Contains(loweredError.Error(), "a cast the runtime can't check") {
		test.Fatalf("want the existing checked receiver cast refusal, got %v", loweredError)
	}
}

func TestMethodBindRecordBivarianceRefusal(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/bind_runtime/record_nonfunction.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	_, loweredError := lowered(test, path)
	want := path +
		":9:5: Adamic 0.1 refuses a function taking Dictionary seen as one taking Record<string, " +
		"string | (() => void)> " +
		"(tsc relates a method's parameters both ways), so it can be handed what it can't take; " +
		"write the method as a property holding a function (handle: (animal: Animal) => void), which " +
		"tsc checks one way, " +
		"or take the wider type in the method (method-signature-style)"
	if loweredError == nil || loweredError.Error() != want {
		test.Fatalf("want %q, got %v", want, loweredError)
	}
}

// Expected native failures use run/disagreement, separately from Node's TypeError.
func TestMethodBindRecordNonfunction(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/bind_runtime/record_nonfunction_after_call.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	if truth.exitCode == 0 || !strings.Contains(string(truth.stderr), "TypeError") {
		test.Fatalf("source Node must throw TypeError: %+v", truth)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	want := run{exitCode: 70, stderr: []byte("adamic: panic: TypeError: record key 'm' is not a function\n")}
	sanitized, _ := nativelyUncached(test, program)
	for _, got := range []run{sanitized, releasedUncached(test, program)} {
		if diff := disagreement(want, got); diff != "" {
			test.Fatalf("%s: %+v", diff, got)
		}
	}
}

// A bound closure calls its target with the arguments its bound type names, while JavaScript's bind hands
// on every argument the bound function receives (#04f5s0s, Language's J-xet5sem). seen declares an index,
// and held as (shape) => boolean, then bound, find's index never reached it: narrow_type printed "seen at
// undefined" twice on both backends where Node prints "seen at 0" and "seen at 1", and narrow_default,
// its defaulted twin, prints -1. Each stops at the bind, naming both counts, until the bound closure
// forwards every argument.
// own_type, bound as seen's own type, and narrow_direct, passed with no bind, agree with Node natively
// under the sanitizers, released, and on the JavaScript backend. The stored .a is Node's source, and its
// .ts copy is what lowers, as predicate_parameter's pins do: the .a refuses find's `array[i]!` first.
// The count asks only the functions the allocation flow says can be the bound value, so a bind whose
// reach names its functions counts those alone. The four optional-property fixtures have unknown
// allocation reach, but the name scan reads every initialization and write of f, so all four now
// lower and agree. known_reach binds only one beside two, another Unary with two parameters; the
// known allocation reach still takes precedence. Mutants are recorded beside Lower's tests.
// Ruling: Adamic.md#functions.bind-parameter-count.
func TestFunctionBindExtraParameters(test *testing.T) {
	test.Parallel()
	const seen = "seen at 0\nseen at 1\ncircle\n"
	const narrowCount = "bind of a function that declares 2 parameters where the type it's bound as names 1"
	for _, probe := range []struct{ name, nodeOut, site, what string }{
		{"narrow_type", seen, "narrow.bind(undefined)", narrowCount},
		{"narrow_default", seen, "narrow.bind(undefined)", narrowCount},
		{"own_type", seen, "", ""},
		{"narrow_direct", seen, "", ""},
		{"known_reach", "2\n2\n", "", ""},
		{"absent_property", "10\nundefined\n", "", ""},
		{"present_property", "10\nfunction\n42\n", "", ""},
		{"absent_fixed_property", "10\nundefined\n", "", ""},
		{"null_property", "10\nundefined\n", "", ""},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			witness, checked := predicateInputFrom(test, "go/tests/oracle/testdata/bind_extra_parameters", probe.name)
			node := onNode(test, witness)
			if difference := disagreement(run{stdout: []byte(probe.nodeOut)}, node); difference != "" {
				test.Fatalf("source Node: %s, stdout %q", difference, node.stdout)
			}
			program, loweredError := lowered(test, checked)
			if probe.what == "" {
				if loweredError != nil {
					test.Fatal(loweredError)
				}
				sanitized, _ := nativelyUncached(test, program)
				for index, got := range []run{
					sanitized,
					releasedUncached(test, program),
					onJavaScriptBackend(test, program),
				} {
					if difference := disagreement(node, got); difference != "" {
						test.Fatalf(
							"%s on %s: exit %d, stdout %q, stderr %q",
							difference,
							[]string{"sanitized native", "release native", "the JavaScript backend"}[index],
							got.exitCode,
							got.stdout,
							got.stderr,
						)
					}
				}
				return
			}
			if loweredError == nil {
				sanitized, _ := nativelyUncached(test, program)
				javaScript := onJavaScriptBackend(test, program)
				test.Fatalf(
					"lowered: sanitized native stdout %q (%s), the JavaScript backend stdout %q (%s)",
					sanitized.stdout,
					disagreement(node, sanitized),
					javaScript.stdout,
					disagreement(node, javaScript),
				)
			}
			source, readError := os.ReadFile(checked)
			if readError != nil {
				test.Fatal(readError)
			}
			site := ""
			for number, line := range strings.Split(string(source), "\n") {
				if column := strings.Index(line, probe.site); column >= 0 {
					site = fmt.Sprintf("%s:%d:%d", checked, number+1, column+1)
				}
			}
			var notYet *lower.NotYet
			if !errors.As(loweredError, &notYet) || notYet.What != probe.what || notYet.Where != site {
				test.Fatalf("want NotYet %q at %s, got %v", probe.what, site, loweredError)
			}
		})
	}
}

// The name fallback admits a readable f beside unrelated copies and computed writes, even
// though two is held as Unary elsewhere and the allocation-flow projection is unknown.
func TestFunctionBindNameReach(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/bind_name_reach.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	if difference := disagreement(run{stdout: []byte("2\n3\n4\n")}, truth); difference != "" {
		test.Fatalf("source Node: %s", difference)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	sanitized, leaked, comparable := nativelyCheckingLeaks(test, program, true)
	if leaked != "" || !comparable {
		test.Fatalf("sanitized native: leaked %q, comparable %t", leaked, comparable)
	}
	for index, actual := range []run{sanitized, releasedUncached(test, program), onJavaScriptBackend(test, program)} {
		if difference := disagreement(truth, actual); difference != "" {
			test.Fatalf(
				"%s: %s",
				[]string{"sanitized native", "release native", "JavaScript backend"}[index],
				difference,
			)
		}
	}
}
