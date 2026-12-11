package lower

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
)

// Lower's parameter roads must stop before a callee can install browser behind its constant read.
func TestHostBindingProcessParameterMutationRoadsStop(test *testing.T) {
	test.Parallel()
	for _, parameter := range []struct{ name, generic, of string }{
		{"generic", "<T extends object>", "T"},
		{"unknown", "", "unknown"},
		{"object", "", "object"},
	} {
		for _, operation := range []string{
			"Reflect.set(o, 'browser', 1);",
			"Object.defineProperty(o, 'browser', { value: 1 });",
			"Object.assign(o, { browser: 1 });",
			"(o as { browser?: number }).browser = 1;",
		} {
			test.Run(parameter.name+"/"+operation, func(test *testing.T) {
				test.Parallel()
				directory := test.TempDir()
				core := processDeclaration +
					"function mutate" +
					parameter.generic +
					"(o: " +
					parameter.of +
					"): void {\n" +
					operation +
					"\n}\nexport function run(): void {\nif (typeof process !== 'undefined') { mutate(process); console.log(String(process.browser)); }\n}\n"
				for name, source := range map[string]string{
					"core.ts": core,
					"main.ts": "import 'node:process';\nimport { run } from './core.ts';\nrun();\n",
				} {
					if writeError := os.WriteFile(
						filepath.Join(directory, name),
						[]byte(source),
						0o644,
					); writeError != nil {
						test.Fatal(writeError)
					}
				}
				program, loadError := load.Load([]string{filepath.Join(directory, "main.ts")})
				if loadError != nil {
					if parameter.name != "unknown" ||
						!strings.Contains(loadError.Error(), "error TS2769:") ||
						(!strings.HasPrefix(operation, "Reflect.set") &&
							!strings.HasPrefix(operation, "Object.assign")) {
						test.Fatalf("unexpected Load stop: %v", loadError)
					}
					test.Logf("Load: %v", loadError)
					return
				}
				_, lowerError := Lower(test.Context(), program)
				var notYet *NotYet
				var refused *Refused
				if !errors.As(lowerError, &notYet) && !errors.As(lowerError, &refused) {
					test.Fatalf(
						"mutation road did not stop; compare its run with Node before changing lowering: %v",
						lowerError,
					)
				}
				test.Log(lowerError)
			})
		}
	}
}
