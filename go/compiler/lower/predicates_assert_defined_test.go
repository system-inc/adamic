package lower

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func TestAssertDefinedPredicate(test *testing.T) {
	test.Parallel()
	const branded = `interface Branded {
		readonly kind: number;
		readonly _brand: undefined;
		readonly text: string;
	}
	`
	const array = `[{ kind: 1, _brand: undefined, text: "kept" }]`
	const assertion = `function assertIsDefined<T>(value: T, message?: string): asserts value is NonNullable<T> {
		if (message !== undefined) console.log(message);
	}
	`
	const use = `function use(values: readonly Branded[] | undefined): void {
		assertIsDefined(values, "assertion body");
		console.log(values[0]?.text ?? "missing");
	}
	`
	absentUse := func(absent string) string {
		return fmt.Sprintf(`function use(values: readonly Branded[] | %s): void {
			assertIsDefined(values, "assertion body");
			console.log("past assertion");
		}
		use(%s);`, absent, absent)
	}
	const refusal = "a branded supertype inside a checked predicate's array target"

	for _, probe := range []struct {
		name, source, nodeOut, stop, absent string
	}{
		{"present", branded + assertion + use + "use(" + array + ");", "assertion body\nkept\n", "", ""},
		{
			"undefined",
			branded + assertion + absentUse("undefined"),
			"assertion body\npast assertion\n",
			"",
			"undefined",
		},
		{"null", branded + assertion + absentUse("null"), "assertion body\npast assertion\n", "", "null"},
		{"narrower_target", branded + `
		interface Narrower extends Branded { readonly extra: number; }
		function assertNarrower(values: readonly Branded[] | undefined): asserts values is readonly Narrower[] {}
		function use(values: readonly Branded[] | undefined): void {
			assertNarrower(values);
			console.log("past assertion");
		}
		use(` + array + `);`, "past assertion\n", refusal, ""},
		{"predicate", branded + `
		function isDefined(values: readonly Branded[] | undefined): values is readonly Branded[] { return true; }
		function use(values: readonly Branded[] | undefined): void {
			if (isDefined(values)) console.log("past predicate");
		}
		use(` + array + `);`, "past predicate\n", refusal, ""},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path := writeAgreementSource(test, "main.ts", probe.source)
			runner, absolutePathError := filepath.Abs("../../tests/oracle/node/node.mjs")
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			run := func(command *exec.Cmd, stdout, stderr string, code int) {
				test.Helper()
				var out bytes.Buffer
				var diagnostic bytes.Buffer
				command.Stdout, command.Stderr = &out, &diagnostic
				status := 0
				if runError := command.Run(); runError != nil {
					var exit *exec.ExitError
					if !errors.As(runError, &exit) {
						test.Fatal(runError)
					}
					status = exit.ExitCode()
				}
				if status != code || out.String() != stdout || diagnostic.String() != stderr {
					test.Fatalf(
						"%s: exit %d stdout %q stderr %q; want %d %q %q",
						command.Path,
						status,
						out.String(),
						diagnostic.String(),
						code,
						stdout,
						stderr,
					)
				}
			}
			run(exec.Command("node", "--disable-warning=ExperimentalWarning", runner, path), probe.nodeOut, "", 0)

			program, lowerTypeScriptAssertionSourceError := lowerTypeScriptAssertionSource(test, probe.source)
			if probe.stop != "" {
				var stop *NotYet
				if !errors.As(lowerTypeScriptAssertionSourceError, &stop) || stop.What != probe.stop {
					test.Fatalf("want NotYet %q, got %v", probe.stop, lowerTypeScriptAssertionSourceError)
				}
				return
			}
			if lowerTypeScriptAssertionSourceError != nil {
				test.Fatal(lowerTypeScriptAssertionSourceError)
			}
			if program.PredicateChecks.Checked != 1 || len(program.PredicateChecks.Sites) != 1 {
				test.Fatalf("want one checked predicate site, got %+v", program.PredicateChecks)
			}

			stdout, diagnostic, status := probe.nodeOut, "", 0
			site := program.PredicateChecks.Sites[0]
			absent := "undefined"
			if probe.absent != "" {
				absent = probe.absent
			}
			message := fmt.Sprintf(
				"predicate assertIsDefined at %s asserts branch: source readonly Branded[] | %s, target readonly Branded[]",
				site.Where,
				absent,
			)
			if probe.absent != "" {
				stdout, status = "assertion body\n", 70
				diagnostic = "adamic: panic: " + message + "\n"
			}

			checks := 0
			for _, function := range program.Functions {
				walk(function.Body, func(node any) bool {
					if value, ok := node.(ir.Coalesce); ok && value.Panic != nil {
						if words, ok := value.Panic.(ir.StringConstant); ok && program.Strings[words.Index] == message {
							checks++
						}
					}
					return true
				})
			}
			if checks != 1 {
				test.Fatalf("want one assertion presence check, got %d", checks)
			}
			js := filepath.Join(test.TempDir(), "generated.mjs")
			if writeError := os.WriteFile(js, []byte(javascript.JavaScript(program)), 0o600); writeError != nil {
				test.Fatal(writeError)
			}
			run(exec.Command("node", "--disable-warning=ExperimentalWarning", runner, js), stdout, diagnostic, status)
			binary := filepath.Join(test.TempDir(), "native")
			if buildError := native.Build(
				native.C(program),
				binary,
				native_runtime.Options{Sanitize: true},
			); buildError != nil {
				test.Fatal(buildError)
			}
			command := exec.Command(binary)
			command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1")
			run(command, stdout, diagnostic, status)
		})
	}
}
