package lower

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// Node runs the original sources. Successful generated programs match it byte
// for byte; checked failures have an independent complete exit-70 contract.
// Ruling: Adamic.md#narrowing.bodyless-predicate-overload.
func TestPredicateOverloadRuntime(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, nodeOut, checkedOut, message string
		checked                            bool
	}{
		{"parser_every_result", "overload declarations loaded\n", "", "", false},
		{"parser_some_result", "overload declarations loaded\n", "", "", false},
		{"overload_some", "true:false\n", "", "", false},
		{"overload_some_empty", "false\n", "", "", false},
		{"overload_some_false_valid", "undefined\n", "", "", false},
		{"overload_some_false_read", "array\n", "", "overload 1 of some result: predicate array is false", true},
		{"overload_some_objects", "1\n", "", "", false},
		// Its else prints without reading xs, so the lying false side is unobservable and it agrees with Node
		// (#39wtqdj).
		{"overload_some_true_only", "absent\n", "", "", false},
		{"overload_callback", "true\n", "", "", false},
		{"overload_erased", "true:false\n", "", "", false},
		{"overload_checked", "called\ntext\n", "called\n", "overload 1 of lie result: predicate value is false", true},
		{"overload_false", "called\n1\n", "called\n", "overload 1 of lie result: predicate value is false", true},
		{"overload_once", "argument\ncalled\ntrue\n", "argument\ncalled\n", "true", true},
		{"overload_every", "name\ntrue\n", "", "", false},
		{
			"overload_array_alias",
			"called\n1\n",
			"called\n",
			"overload 1 of corrupt result: predicate array is false",
			true,
		},
		{
			"overload_assertion",
			"called\ntext\n",
			"called\n",
			"overload 1 of lie result: predicate value is false",
			true,
		},
		{"overload_nominal", "called\ntrue\n", "called\n", "true", true},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			extension := ".a"
			if probe.name == "parser_every_result" || probe.name == "overload_every" {
				extension = ".ts"
			}
			path, absolutePathError := filepath.Abs("testdata/predicates/" + probe.name + extension)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			run := func(command *exec.Cmd, stdout, stderr string, code int) {
				test.Helper()
				var output bytes.Buffer
				var errors bytes.Buffer
				command.Stdout = &output
				command.Stderr = &errors
				runError := command.Run()
				got := 0
				if runError != nil {
					if exit, ok := runError.(*exec.ExitError); ok {
						got = exit.ExitCode()
					} else {
						test.Fatal(runError)
					}
				}
				if got != code || output.String() != stdout || errors.String() != stderr {
					test.Fatalf(
						"%s: exit %d, stdout %q, stderr %q; want exit %d, stdout %q, stderr %q",
						command.Path,
						got,
						output.String(),
						errors.String(),
						code,
						stdout,
						stderr,
					)
				}
			}
			source, readError := os.ReadFile(path)
			if readError != nil {
				test.Fatal(readError)
			}
			// Checked witnesses opt into .ts; .a now requires a body proof.
			lowerInput := lowerTypeScriptAssertionSource
			program, lowerInputError := lowerInput(test, string(source))
			if lowerInputError != nil {
				test.Fatal(lowerInputError)
			}
			// Behavior cannot count proven, checked, or unobservable predicate sites.
			if counts, ok := map[string][3]int{
				"overload_some_empty":      {0, 1, 1},
				"overload_some_false_read": {0, 2, 0},
				"overload_some_true_only":  {0, 1, 1},
				"overload_checked":         {0, 1, 1},
				"overload_false":           {0, 2, 0},
				"overload_assertion":       {0, 1, 0},
			}[probe.name]; ok {
				got := program.PredicateChecks
				if got.Proven != counts[0] || got.Checked != counts[1] || got.Unobservable != counts[2] {
					test.Fatalf("predicate counts: %+v, want %v (proven, checked, unobservable)", got, counts)
				}
			}
			// Behavior cannot see the elimination of a redundant predicate check.
			if probe.name == "overload_erased" {
				for _, constant := range program.Strings {
					if strings.Contains(constant, "overload 1 of isNumber result:") {
						test.Fatal("body-proven predicate kept a result check")
					}
				}
			}
			stdout, stderr, code := probe.nodeOut, "", 0
			if probe.checked {
				stdout = probe.checkedOut
				site := program.PredicateChecks.Sites[0]
				branch := "true"
				if probe.name == "overload_false" || probe.name == "overload_some_false_read" {
					branch = "false"
				}
				if probe.name == "overload_assertion" {
					branch = "asserts"
				}
				reason := site.Directions[0].Reason
				types := strings.Split(reason, " -> ")
				stderr = "adamic: panic: predicate " +
					site.Function +
					" at " +
					site.Where +
					" " +
					branch +
					" branch: source " +
					types[0] +
					", target " +
					types[1] +
					"\n"
				code = 70
			}
			binary := filepath.Join(test.TempDir(), "native")
			if buildError := native.Build(
				native.C(program),
				binary,
				native_runtime.Options{Sanitize: true},
			); buildError != nil {
				test.Fatal(buildError)
			}
			command := exec.Command(binary)
			run(command, stdout, stderr, code)
			var checkedFailure *nodeObservation
			if probe.checked {
				checkedFailure = &nodeObservation{[]byte(stdout), []byte(stderr), code}
			}
			compareAgreement(test, runAgreementNode(test, path), nodeObservation{[]byte(probe.nodeOut), nil, 0})
			agreeEntry(test, path, program, 0, checkedFailure, nil)
		})
	}
}

func TestIndirectPredicateOverloadIsPending(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(
		test,
		`function lie(value: number | string): value is number; function lie(value: number | string): boolean { return true; } const alias=lie; alias("text");`,
	)
	if lowerSourceError == nil ||
		!strings.Contains(lowerSourceError.Error(), "indirect call of a checked predicate overload") {
		test.Fatalf("want explicit indirect-call capability gap, got %v", lowerSourceError)
	}
}
