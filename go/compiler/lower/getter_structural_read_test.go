package lower

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// A field read through a structural type can reach a class's getter at run time (#1w5bve2's
// getter_order.ts), and the passes after lowering treat an ir.Property as running no code. That
// holds because finishAccessors (lowering_class_accessors.go) rewrites every read of a name any class declares
// as an accessor into a call of that name's dispatcher, before flow, reuse, regions and emit see the
// IR (#gm8tx0n, Memory's read, Oct 30). So a getter's effects are a call's effects there. Each fixture
// reads `extra` through `Reader` from a class whose getter does what a borrow, a reuse or an escape
// decision must not miss: it replaces an element the caller holds from a loop over the array, drops the
// last reference to an object the caller read from a field, or stores its receiver in a module array.
// Each agrees with Node on native under ASan, its leak check and UBSan, and on the JavaScript backend,
// in .a and .ts, and no ir.Property reading `extra` survives lowering outside its dispatcher. Mutant:
// finishAccessors leaves reads alone, which reddens the IR check in all three.
func TestGetterReachedByAStructuralReadIsACall(test *testing.T) {
	test.Parallel()
	for _, fixture := range []struct{ name, stdout string }{
		{"array_borrow", "first7-1\nsecond7-2\n"},
		{"field_borrow", "start3-1\nnext1-2\n"},
		{"escape", "-made1\n-made2\nmade1\nmade2\n"},
	} {
		source, readError := os.ReadFile("testdata/getter_structural_read/" + fixture.name + ".ts")
		if readError != nil {
			test.Fatal(readError)
		}
		for _, extension := range []string{".a", ".ts"} {
			test.Run(fixture.name+extension, func(test *testing.T) {
				test.Parallel()
				var program *ir.Program
				var lowerError error
				if extension == ".a" {
					program, lowerError = lowerSource(test, string(source))
				} else {
					program, lowerError = lowerTypeScriptAssertionSource(test, string(source))
				}
				if lowerError != nil {
					test.Fatal(lowerError)
				}
				survivors := 0
				inspect := func(node any) bool {
					if read, ok := node.(ir.Property); ok && read.Name == "extra" {
						survivors++
					}
					return true
				}
				// The dispatcher, property_get:extra, keeps one: the slot read it falls back to when the
				// object holds no accessor (lowering_class_accessors.go), which runs no getter.
				walk(program.Main, inspect)
				for _, function := range program.Functions {
					if function.Name != "property_get:extra" {
						walk(function.Body, inspect)
					}
				}
				if survivors != 0 {
					test.Fatalf(
						"%d ir.Property reads of the accessor extra survive lowering outside its dispatcher; each should be the dispatcher's call",
						survivors,
					)
				}
				directory := test.TempDir()
				binary := filepath.Join(directory, "native")
				if buildError := native.Build(
					native.C(program),
					binary,
					native_runtime.Options{Sanitize: true},
				); buildError != nil {
					test.Fatal(buildError)
				}
				runner, absolutePathError := filepath.Abs("../../tests/oracle/node/node.mjs")
				if absolutePathError != nil {
					test.Fatal(absolutePathError)
				}
				generated := filepath.Join(directory, "generated.mjs")
				if writeError := os.WriteFile(
					generated,
					[]byte(javascript.JavaScript(program)),
					0o644,
				); writeError != nil {
					test.Fatal(writeError)
				}
				for _, command := range []*exec.Cmd{
					exec.Command(binary),
					exec.Command("node", "--disable-warning=ExperimentalWarning", runner, generated),
				} {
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
					if out.String() != fixture.stdout || errs.Len() != 0 {
						test.Fatalf(
							"%s: stdout %q stderr %q; want %q, as Node prints",
							command.Path,
							out.String(),
							errs.String(),
							fixture.stdout,
						)
					}
				}
			})
		}
	}
}
