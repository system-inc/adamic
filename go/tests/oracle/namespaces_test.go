package oracle

import (
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func init() {
	// Reads: go/tests/typescript/fixtures/namespaces/08_parser_jsdoc_nested.a
	// Reads: go/tests/typescript/namespaces/init_sys/cwd-control.a
	// Reads: go/tests/typescript/namespaces/init_sys/realpath-control.a
	for _, path := range []string{
		"go/tests/typescript/namespaces/live_export/live.a",
		"go/tests/oracle/testdata/namespaces_repeated_var.a",
		"go/tests/oracle/testdata/namespaces_nested.a",
		"go/tests/oracle/testdata/namespaces_pair/main.a",
		"go/tests/oracle/testdata/namespaces_parser_enums.a",
		"go/tests/oracle/testdata/namespaces_parser_state.a",
		"go/tests/oracle/testdata/namespaces.a",
		"go/tests/oracle/testdata/namespaces_modules/main.a",
		"go/tests/oracle/testdata/namespaces_parser_body.a",
		"go/tests/oracle/testdata/namespaces_debug_state.a",
		"go/tests/oracle/testdata/namespaces_debug_modules/main.a",
		"go/tests/typescript/fixtures/namespaces/08_parser_jsdoc_nested.a",
		"go/tests/oracle/testdata/namespaces_parser_factory.a",
		"go/tests/oracle/testdata/namespaces_debug_probe.a",
		"go/tests/oracle/testdata/namespaces_observed_narrowing.a",
		"go/tests/oracle/testdata/namespaces_map_before.a",
		"go/tests/oracle/testdata/namespaces_safe_initialization.a",
		"go/tests/oracle/testdata/namespaces_call_graph.a",
		"go/tests/oracle/testdata/namespaces_call_cycle.a",
		"go/tests/typescript/namespaces/init_sys/realpath-control.a",
		"go/tests/typescript/namespaces/init_sys/cwd-control.a",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{path, true, false})
	}
	fixtures = append(fixtures, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/namespaces_unready.a", true, true})

	for _, path := range []string{
		"go/tests/oracle/testdata/namespaces_unknown_before.a",
		"go/tests/oracle/testdata/namespaces_unknown_function_before.a",
		"go/tests/oracle/testdata/namespaces_unknown_write_before.a",
		"go/tests/oracle/testdata/namespaces_unknown_void_before.a",
		"go/tests/oracle/testdata/namespaces_unknown_enum_before.a",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{path, true, false})
	}

	// Reads: go/tests/typescript/namespaces/shapes/*.a
	for _, name := range []string{
		"BuilderState",
		"JsxNames",
		"ReactNames",
		"BinaryExpressionState",
		"Parser.JSDocParser",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{"go/tests/typescript/namespaces/shapes/" + name + ".a", true, false})
	}

}

func TestNamespaceSemanticMutants(test *testing.T) {
	test.Parallel()
	for _, family := range []string{
		"wrong scoped function",
		"wrong scoped constant",
		"wrong namespace enum",
		"wrong body order",
		"wrong exported state",
		"wrong debug initialization",
		"drop returned assignment",
		"wrong factory binding",
	} {
		test.Run(family, func(test *testing.T) {
			test.Parallel()
			fixture := "namespaces.a"
			if family == "wrong debug initialization" {
				fixture = "namespaces_debug_probe.a"
			}
			if family == "wrong factory binding" {
				fixture = "namespaces_parser_factory.a"
			}
			if family == "drop returned assignment" {
				fixture = "../../typescript/fixtures/namespaces/08_parser_jsdoc_nested.a"
			}
			if family == "wrong exported state" {
				fixture = "namespaces_debug_state.a"
			}
			if family == "wrong body order" {
				fixture = "namespaces_parser_body.a"
			}
			if family == "wrong namespace enum" {
				fixture = "namespaces_parser_enums.a"
			}
			path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata", fixture))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			changed := false
			if family == "wrong debug initialization" {
				for index, statement := range program.Main {
					if declared, ok := statement.(ir.Declare); ok &&
						program.Locals[declared.Local].Name == "isDebugging" {
						declared.Value = ir.BooleanConstant{Value: true}
						program.Main[index] = declared
						changed = true
					}
				}
			} else if family == "wrong factory binding" {
				for index, statement := range program.Main {
					if assign, ok := statement.(ir.Assign); ok &&
						program.Locals[assign.Local].Name == "factoryCreateNumericLiteral" {
						if property, ok := assign.Value.(ir.Property); ok {
							property.Name = "createLiteralLikeNode"
							assign.Value = property
							program.Main[index] = assign
							changed = true
						}
					}
				}
			} else if family == "drop returned assignment" {
				for index := range program.Functions {
					if program.Functions[index].Name != "nextTokenJSDoc" {
						continue
					}
					for at, statement := range program.Functions[index].Body {
						if assign, ok := statement.(ir.Assign); ok {
							program.Functions[index].Body[at] = ir.Evaluate{Value: assign.Value}
							changed = true
						}
					}
				}
			} else if family == "wrong exported state" {
				for index, statement := range program.Main {
					if assign, ok := statement.(ir.Assign); ok &&
						program.Locals[assign.Local].Name == "currentLogLevel" {
						if constant, ok := assign.Value.(ir.NumberConstant); ok && constant.Value == 3 {
							assign.Value = ir.NumberConstant{Value: 30}
							program.Main[index] = assign
							changed = true
							break
						}
						// A qualified write snapshots its RHS before the write check.
						if read, ok := assign.Value.(ir.Read); ok {
							for at, statement := range program.Main {
								if declared, ok := statement.(ir.Declare); ok && declared.Local == read.Local {
									if number, ok := declared.Value.(ir.NumberConstant); ok && number.Value == 3 {
										declared.Value = ir.NumberConstant{Value: 30}
										program.Main[at] = declared
										changed = true
									}
								}
							}
						}
						if changed {
							break
						}

					}
				}
			} else if family == "wrong body order" {
				positions := []int{}
				for index, statement := range program.Main {
					if _, ok := statement.(ir.WriteLine); ok {
						positions = append(positions, index)
					}
				}
				if len(positions) >= 2 {
					first, second := positions[len(positions)-2], positions[len(positions)-1]
					program.Main[first], program.Main[second] = program.Main[second], program.Main[first]
					changed = true
				}
			} else if family == "wrong namespace enum" {
				for _, statement := range program.Main {
					declaration, ok := statement.(ir.Declare)
					if !ok {
						continue
					}
					literal, ok := declaration.Value.(ir.ObjectLiteral)
					if !ok {
						continue
					}
					if program.Locals[declaration.Local].Name == "ParsingContext" {
						for index := range literal.Fields {
							if literal.Fields[index].Name == "SourceElements" {
								literal.Fields[index].Value = ir.NumberConstant{Value: 99}
								changed = true
							}
						}
					}
				}
			} else if family == "wrong scoped function" {
				for index := range program.Functions {
					if program.Functions[index].Name == "left" {
						program.Functions[index].Body = []ir.Statement{ir.Return{Value: ir.NumberConstant{Value: 90}}}
						changed = true
					}
				}
			} else {
				for index, statement := range program.Main {
					declaration, ok := statement.(ir.Declare)
					if ok && program.Locals[declaration.Local].Name == "offset" {
						if constant, ok := declaration.Value.(ir.NumberConstant); ok && constant.Value == 10 {
							declaration.Value = ir.NumberConstant{Value: 99}
							program.Main[index] = declaration
							changed = true
							break
						}
					}
				}
			}
			if !changed {
				test.Fatal("mutant changed no namespace binding")
			}
			binary := filepath.Join(test.TempDir(), "mutant")
			if buildError := native.Build(
				native.C(program),
				binary,
				native_runtime.Options{Sanitize: true},
			); buildError != nil {
				test.Fatal(buildError)
			}
			result := executeWith(
				test,
				[]string{"ASAN_OPTIONS=detect_leaks=0", "UBSAN_OPTIONS=halt_on_error=1"},
				binary,
			)
			if result.exitCode != 0 || len(result.stderr) != 0 {
				test.Fatalf("mutant must finish cleanly: %+v", result)
			}
			if difference := disagreement(onNode(test, path), result); difference != "stdout differs" {
				test.Fatalf("not caught by Node: %q", difference)
			}
			test.Log("caught by Node stdout; exit 0 with clean sanitizers")
		})
	}
}

func TestNamespaceStateMutants(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct{ name, path string }{
		{"lose assignment", "namespaces_parser_state.a"},
		{"lose hoisting", "namespaces_parser_state.a"},
		{"skip ready check", "namespaces_unready.a"},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			path, pathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata", testCase.path))
			if pathError != nil {
				test.Fatal(pathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			changed := false
			if testCase.name == "lose hoisting" {
				kept := []ir.Statement{}
				for _, statement := range program.Main {
					if declaration, ok := statement.(ir.Declare); ok &&
						program.Locals[declaration.Local].Name == "token" {
						changed = true
					} else {
						kept = append(kept, statement)
					}
				}
				program.Main = kept
			}
			for index := range program.Functions {
				body := program.Functions[index].Body
				for at, statement := range body {
					if testCase.name == "lose assignment" {
						if assign, ok := statement.(ir.Assign); ok && program.Locals[assign.Local].Name == "text" {
							body[at] = ir.Evaluate{Value: assign.Value}
							changed = true
						}
					} else if returned, ok := statement.(ir.Return); ok && testCase.name == "skip ready check" {
						if read, ok := returned.Value.(ir.Read); ok && read.Checked {
							read.Checked = false
							returned.Value = read
							body[at] = returned
							changed = true
						}
					}
				}
			}
			if !changed {
				test.Fatal("mutant changed nothing")
			}
			binary := filepath.Join(test.TempDir(), "mutant")
			if buildError := native.Build(
				native.C(program),
				binary,
				native_runtime.Options{Sanitize: true},
			); buildError != nil {
				test.Fatal(buildError)
			}
			observed := executeWith(
				test,
				[]string{"ASAN_OPTIONS=detect_leaks=0", "UBSAN_OPTIONS=halt_on_error=1"},
				binary,
			)
			if testCase.name == "skip ready check" {
				if expected := onJavaScriptBackend(
					test,
					mustLowerNamespace(test, path),
				); observed.exitCode == expected.exitCode {
					test.Fatal("ready check mutant survived")
				}
				test.Log("caught by checked JavaScript exit comparison")
			} else {
				if disagreement(onNode(test, path), observed) == "" {
					test.Fatal("lost assignment survived")
				}
				test.Log("caught by Node comparison")
			}
		})
	}
}
func mustLowerNamespace(test *testing.T, path string) *ir.Program {
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	return program
}
