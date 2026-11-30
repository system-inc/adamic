package lower

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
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

func TestRelativePredicateWiden(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct {
		name, source, nodeOut string
		stops                 bool
	}{
		{"honest", `const input: NonIncrementalBuildInfo = { version: "claim", root: ["a", "b"], errors: true, checkPending: true }; show(input);`, "yes\n", false},
		{"number_false", `const input = { version: "reject", root: ["a", 1] }; show(input);`, "no\n", false},
		{"number_lie", `const input = { version: "claim", root: ["a", 1] }; show(input);`, "yes\n", true},
		{"hole_value_lie", `const input = { version: "claim", root: ["a", undefined] }; show(input);`, "yes\n", true},
		{"numeric_storage_lie", `const input = { version: "claim", root: [1] }; show(input);`, "yes\n", true},
		{"false_false", `const input = { version: "reject", root: ["a"], errors: false }; show(input);`, "no\n", false},
		{"false_lie", `const input = { version: "claim", root: ["a"], errors: false }; show(input);`, "yes\n", true},
		{"missing", `const input = { version: "claim", root: ["a"] }; show(input);`, "yes\n", false},
		{"undefined", `const input = { version: "claim", root: ["a"], errors: undefined, checkPending: undefined }; show(input);`, "yes\n", false},
		{"nonarray_false", `const input = { version: "reject", root: "a" }; show(input);`, "no\n", false},
		{"nonarray_lie", `const input = { version: "claim", root: "a" }; show(input);`, "yes\n", true},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			path := writeAgreementSource(t, "main.ts", refinedBuildInfo+probe.source)
			runner := relativeWidenNode(t)
			runRelativeWiden(t, exec.Command("node", "--disable-warning=ExperimentalWarning", runner, path), probe.nodeOut, false)
			loaded, err := load.Load([]string{path})
			if err != nil {
				t.Fatal(err)
			}
			program, err := Lower(context.Background(), loaded)
			if err != nil {
				t.Fatal(err)
			}
			if program.PredicateChecks.Checked == 0 {
				t.Fatal("expected a checked predicate")
			}
			binary := filepath.Join(t.TempDir(), "native")
			if err := native.Build(native.C(program), binary, native_runtime.Options{Sanitize: true}); err != nil {
				t.Fatal(err)
			}
			nativeRun := exec.Command(binary)
			nativeRun.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1")
			generated := writeAgreementSource(t, "generated.mjs", javascript.JavaScript(program))
			for _, command := range []*exec.Cmd{
				nativeRun, exec.Command("node", "--disable-warning=ExperimentalWarning", runner, generated),
			} {
				runRelativeWiden(t, command, probe.nodeOut, probe.stops)
			}
		})
	}
}

func TestRelativePredicateWidenFallbackAgrees(t *testing.T) {
	t.Parallel()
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
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			source := claim + probe.source
			path := writeAgreementSource(t, "main.ts", source)
			runRelativeWiden(t, exec.Command("node", "--disable-warning=ExperimentalWarning", relativeWidenNode(t), path), "no\n", false)
			program := lowerAgreementEntry(t, path)
			generated := writeAgreementSource(t, "generated.mjs", javascript.JavaScript(program))
			runRelativeWiden(t, exec.Command("node", "--disable-warning=ExperimentalWarning", relativeWidenNode(t), generated), "no\n", false)
			if code, stdout, stderr := brandedNative(t, program); code != 0 || stdout != "no\n" || stderr != "" {
				t.Fatalf("sanitized native: exit %d, stdout %q, stderr %q; want exit 0, stdout %q, empty stderr", code, stdout, stderr, "no\n")
			}
		})
	}
}

func relativeWidenNode(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs("../../oracle/node.mjs")
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func runRelativeWiden(t *testing.T, command *exec.Cmd, stdout string, stops bool) {
	t.Helper()
	var stderr strings.Builder
	command.Stderr = &stderr
	out, err := command.Output()
	if stops {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 70 && len(out) == 0 &&
			strings.Contains(stderr.String(), " true branch: source BuildInfo, target NonIncrementalBuildInfo") {
			return
		}
		t.Fatalf("%v: want checked true-branch stop, got %v, stdout %q, stderr %q", command.Args, err, out, stderr.String())
	}
	if err != nil || string(out) != stdout || stderr.Len() != 0 {
		t.Fatalf("%v: want stdout %q, got %v, stdout %q, stderr %q", command.Args, stdout, err, out, stderr.String())
	}
}
