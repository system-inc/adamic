package lower

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

const refinedBuildInfo = `
interface BuildInfo { version: string }
interface NonIncrementalBuildInfo extends BuildInfo {
    root: readonly string[];
    errors: true | undefined;
    checkPending: true | undefined;
}
function claim(info: BuildInfo): info is NonIncrementalBuildInfo {
    return info.version === "claim";
}
function show(info: BuildInfo): void {
    console.log(claim(info) ? "yes" : "no");
}
`

func TestRelativePredicateWiden(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, source, nodeOut string
		stops                 bool
	}{
		{
			"honest",
			`const input: NonIncrementalBuildInfo = { version: "claim", root: ["a", "b"], errors: true, checkPending: true }; show(input);`,
			"yes\n",
			false,
		},
		{"number_false", `const input = { version: "reject", root: ["a", 1] }; show(input);`, "no\n", false},
		{"number_lie", `const input = { version: "claim", root: ["a", 1] }; show(input);`, "yes\n", true},
		{"hole_value_lie", `const input = { version: "claim", root: ["a", undefined] }; show(input);`, "yes\n", true},
		{"numeric_storage_lie", `const input = { version: "claim", root: [1] }; show(input);`, "yes\n", true},
		{"false_false", `const input = { version: "reject", root: ["a"], errors: false }; show(input);`, "no\n", false},
		{"false_lie", `const input = { version: "claim", root: ["a"], errors: false }; show(input);`, "yes\n", true},
		{"missing", `const input = { version: "claim", root: ["a"] }; show(input);`, "yes\n", false},
		{
			"undefined",
			`const input = { version: "claim", root: ["a"], errors: undefined, checkPending: undefined }; show(input);`,
			"yes\n",
			false,
		},
		{"nonarray_false", `const input = { version: "reject", root: "a" }; show(input);`, "no\n", false},
		{"nonarray_lie", `const input = { version: "claim", root: "a" }; show(input);`, "yes\n", true},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path := writeAgreementSource(test, "main.ts", refinedBuildInfo+probe.source)
			runner := relativeWidenNode(test)
			runRelativeWiden(
				test,
				exec.Command("node", "--disable-warning=ExperimentalWarning", runner, path),
				probe.nodeOut,
				false,
			)
			loaded, loadError := load.Load([]string{path})
			if loadError != nil {
				test.Fatal(loadError)
			}
			program, lowerError := Lower(context.Background(), loaded)
			if lowerError != nil {
				test.Fatal(lowerError)
			}
			if program.PredicateChecks.Checked == 0 {
				test.Fatal("expected a checked predicate")
			}
			binary := filepath.Join(test.TempDir(), "native")
			if buildError := native.Build(
				native.C(program),
				binary,
				native_runtime.Options{Sanitize: true},
			); buildError != nil {
				test.Fatal(buildError)
			}
			nativeRun := exec.Command(binary)
			nativeRun.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1")
			generated := writeAgreementSource(test, "generated.mjs", javascript.JavaScript(program))
			for _, command := range []*exec.Cmd{
				nativeRun, exec.Command("node", "--disable-warning=ExperimentalWarning", runner, generated),
			} {
				runRelativeWiden(test, command, probe.nodeOut, probe.stops)
			}
		})
	}
}

func TestRelativePredicateWidenFallbackAgrees(test *testing.T) {
	test.Parallel()
	const claim = `
interface BuildInfo { version: string }
function claim(info: BuildInfo): info is Narrow { return info.version === "claim"; }
function show(info: BuildInfo): void { console.log(claim(info) ? "yes" : "no"); }
`
	for _, probe := range []struct{ name, source string }{
		// The untagged road (#0wewj9w) checks reads of root through the view.
		{"other_elements", `interface Narrow extends BuildInfo { root: readonly number[] }
const info = { version: "reject", root: [1] }; show(info);`},
		// The untagged road (#0wewj9w) checks reads of toString through the view.
		{"object_prototype", `interface Narrow extends BuildInfo { toString: true | undefined }
show({ version: "reject" });`},
		// The untagged road (#0wewj9w) checks reads of errors through the view.
		{"class_method", `interface Narrow extends BuildInfo { errors: true | undefined }
class Build { version: string = "reject"; errors(): void {} }
show(new Build());`},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			source := claim + probe.source
			path := writeAgreementSource(test, "main.ts", source)
			runRelativeWiden(
				test,
				exec.Command("node", "--disable-warning=ExperimentalWarning", relativeWidenNode(test), path),
				"no\n",
				false,
			)
			program := lowerAgreementEntry(test, path)
			generated := writeAgreementSource(test, "generated.mjs", javascript.JavaScript(program))
			runRelativeWiden(
				test,
				exec.Command("node", "--disable-warning=ExperimentalWarning", relativeWidenNode(test), generated),
				"no\n",
				false,
			)
			if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != "no\n" || stderr != "" {
				test.Fatalf(
					"sanitized native: exit %d, stdout %q, stderr %q; want exit 0, stdout %q, empty stderr",
					code,
					stdout,
					stderr,
					"no\n",
				)
			}
		})
	}
}

func relativeWidenNode(test *testing.T) string {
	test.Helper()
	path, absolutePathError := filepath.Abs("../../tests/oracle/node/node.mjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return path
}

// runRelativeWiden runs command, the built program, and holds it to stdout, or to the true branch's stop when
// stops says it stops.
//
// Mutates: command is the caller's command to run, whose stderr this collects for the stop's words.
func runRelativeWiden(test *testing.T, command *exec.Cmd, stdout string, stops bool) {
	test.Helper()
	var stderr strings.Builder
	command.Stderr = &stderr
	out, outputError := command.Output()
	if stops {
		var exit *exec.ExitError
		if errors.As(outputError, &exit) && exit.ExitCode() == 70 && len(out) == 0 &&
			strings.Contains(stderr.String(), " true branch: source BuildInfo, target NonIncrementalBuildInfo") {
			return
		}
		test.Fatalf(
			"%v: want checked true-branch stop, got %v, stdout %q, stderr %q",
			command.Args,
			outputError,
			out,
			stderr.String(),
		)
	}
	if outputError != nil || string(out) != stdout || stderr.Len() != 0 {
		test.Fatalf(
			"%v: want stdout %q, got %v, stdout %q, stderr %q",
			command.Args,
			stdout,
			outputError,
			out,
			stderr.String(),
		)
	}
}
