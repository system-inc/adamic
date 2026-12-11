package lower

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

// A merged member's slot is laid Absent, the shape that sends a constructor's region version down the
// construction path (emit_objects.go's constructionFields, #837zjkt slice 2), so an instance newed where the
// caller plans a region, then read and keyed, must stay clean under ASan and agree with Node (Lower's hold on
// #86cmqrp head (2)).
func TestMergedSlotRegionConstruction(test *testing.T) {
	test.Parallel()
	const source = `class Merged { a = 1; }
interface Merged { f?: string; }
function weigh(m: Merged): number {
    return m.a + (m.f === undefined ? 10 : 20);
}
function keys(m: Merged): string {
    return Object.keys(m).join(",");
}
function filled(m: Merged): string {
    m.f = "x";
    return String(m.f) + ":" + Object.keys(m).join(",");
}
console.log(String(weigh(new Merged())));
console.log(keys(new Merged()));
console.log(filled(new Merged()));
`
	program := lowersAndAgreesWithNodeAs(test, source, ".ts")
	code := native.C(program)
	version := regexp.MustCompile(`adamic_\w*Merged_allocate_[0-9a-f]{32}_in\b`)
	called := false
	for _, line := range strings.Split(code, "\n") {
		if version.MatchString(line) || strings.Contains(line, "adamic_region") {
			test.Logf("C: %s", strings.TrimSpace(line))
		}
		if version.MatchString(line) && !strings.HasPrefix(strings.TrimSpace(line), "static ") {
			called = true
		}
	}
	if !called {
		test.Fatal("no caller reaches Merged's region version, so this probe can't see the construction hazard")
	}
	binary := filepath.Join(test.TempDir(), "native")
	if buildError := native.Build(code, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	command := exec.Command(binary)
	command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1")
	var out bytes.Buffer
	var errs bytes.Buffer
	command.Stdout, command.Stderr = &out, &errs
	if runError := command.Run(); runError != nil {
		var exit *exec.ExitError
		if !errors.As(runError, &exit) {
			test.Fatal(runError)
		}
	}
	const want = "11\na\nx:a,f\n"
	if out.String() != want || errs.Len() != 0 {
		test.Fatalf(
			"native under the sanitizers: stdout %q stderr %q; want Node's %q",
			out.String(),
			errs.String(),
			want,
		)
	}
	if report := leak_check.Report(test, code, binary); report != "" {
		test.Fatal(report)
	}
}
