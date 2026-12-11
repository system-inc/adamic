package oracle

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

func init() {
	// Reads: go/tests/typescript/namespaces/parser_stops/native-callable-namespace.a
	// Reads: go/tests/typescript/namespaces/parser_stops/native-namespace-class.a
	// Reads: go/tests/typescript/namespaces/parser_stops/native-namespace-object-receiver.a
	for _, path := range []string{
		"go/tests/typescript/namespaces/parser_stops/native-namespace-object-receiver.a",
		"go/tests/oracle/testdata/namespace_method_receiver.a",
		"go/tests/typescript/namespaces/parser_stops/native-namespace-class.a",
		"go/tests/oracle/testdata/namespace_class_registration.a",
		"go/tests/typescript/namespaces/parser_stops/native-callable-namespace.a",
		"go/tests/oracle/testdata/namespace_callable_properties.a",
	} {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{path, true, false})
	}
}

func TestParserNamespaceReceiver(test *testing.T) {
	test.Parallel()
	parserNamespaceMatchesNode(test, []string{
		"go/tests/typescript/namespaces/parser_stops/native-namespace-object-receiver.a",
		"go/tests/oracle/testdata/namespace_method_receiver.a",
	})
}

func TestParserNamespaceClass(test *testing.T) {
	test.Parallel()
	parserNamespaceMatchesNode(test, []string{
		"go/tests/typescript/namespaces/parser_stops/native-namespace-class.a",
		"go/tests/oracle/testdata/namespace_class_registration.a",
	})
}

func TestParserCallableNamespace(test *testing.T) {
	test.Parallel()
	parserNamespaceMatchesNode(test, []string{
		"go/tests/typescript/namespaces/parser_stops/native-callable-namespace.a",
		"go/tests/oracle/testdata/namespace_callable_properties.a",
	})
}

func TestParserCallableNamespaceMutant(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/namespace_callable_properties.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	changed := false
	root, attached := -1, -1
	for index, function := range program.Functions {
		if function.Name == "log" {
			root = index
		}
		if function.Name == "error" {
			attached = index
		}
	}
	if root < 0 || attached < 0 {
		test.Fatal("mutant found no callable root or attached function")
	}
	redirect := func(value ir.Expression) ir.Expression {
		if call, ok := value.(ir.Call); ok && call.Function == attached {
			call.Function = root
			changed = true
			return call
		}
		return value
	}
	mutateStringExpressions(reflect.ValueOf(&program.Main).Elem(), redirect)
	mutateStringExpressions(reflect.ValueOf(&program.Functions).Elem(), redirect)
	if !changed {
		test.Fatal("mutant changed no actual attached function call")
	}
	compiled, _ := natively(test, program)
	for backend, got := range map[string]run{"native": compiled, "javascript": onJavaScriptBackend(test, program)} {
		if got.exitCode != 0 || len(got.stderr) != 0 || disagreement(truth, got) != "stdout differs" {
			test.Fatalf("%s attached function mutant survived: %+v", backend, got)
		}
		test.Logf("%s attached function confused with callable root caught by Node stdout", backend)
	}
}

func parserNamespaceMatchesNode(test *testing.T, sources []string) {
	test.Helper()
	for _, source := range sources {
		test.Run(source, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, source))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			compiled, sanitized := natively(test, program)
			for backend, got := range map[string]run{
				"native":     compiled,
				"javascript": onJavaScriptBackend(test, program),
			} {
				if diff := disagreement(truth, got); diff != "" {
					test.Fatalf("%s %s: %s; Node %+v; backend %+v", source, backend, diff, truth, got)
				}
			}
			if report := leaks(test, program, sanitized); report != "" {
				test.Fatal(report)
			}
			test.Logf("%s: both backends match Node stdout=%q exit=%d", source, truth.stdout, truth.exitCode)
		})
	}
}

func TestParserNamespaceClassRegistrationMutant(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/namespace_class_registration.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	changed := false
	body := program.Main[:0]
	for _, statement := range program.Main {
		if declaration, ok := statement.(ir.Declare); ok &&
			program.Locals[declaration.Local].Name == "DebugTypeMapper" {
			changed = true
			continue
		}
		body = append(body, statement)
	}
	program.Main = body
	if !changed {
		test.Fatal("mutant omitted no constructor registration")
	}
	compiled, _ := natively(test, program)
	for backend, got := range map[string]run{"native": compiled, "javascript": onJavaScriptBackend(test, program)} {
		if got.exitCode != 70 || !strings.Contains(
			string(got.stderr),
			"ReferenceError: Cannot access 'DebugTypeMapper' before initialization",
		) || disagreement(truth, got) == "" {
			test.Fatalf("%s missing registration mutant survived: %+v", backend, got)
		}
		test.Logf("%s missing constructor registration stopped: %+v", backend, got)
	}
}

func TestParserNamespaceReceiverMutant(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/namespace_method_receiver.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	changed := false
	mutateStringExpressions(reflect.ValueOf(&program.Functions).Elem(), func(value ir.Expression) ir.Expression {
		if property, ok := value.(ir.Property); ok && property.Name == "flags" {
			changed = true
			return ir.NumberConstant{Value: 99}
		}
		return value
	})
	if !changed {
		test.Fatal("mutant changed no actual receiver read")
	}
	compiled, _ := natively(test, program)
	for backend, got := range map[string]run{"native": compiled, "javascript": onJavaScriptBackend(test, program)} {
		if got.exitCode != 0 || len(got.stderr) != 0 || disagreement(truth, got) != "stdout differs" {
			test.Fatalf("%s wrong receiver mutant survived: %+v", backend, got)
		}
		test.Logf("%s namespace receiver substituted for method receiver: Node stdout catches clean exit 0", backend)
	}
}
