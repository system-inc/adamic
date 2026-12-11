package oracle

import (
	"bytes"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func init() {
	for _, name := range []string{"argument_guard", "group_guard"} {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{"go/tests/oracle/testdata/regexp_replace/" + name + ".a", true, true})
	}
	for _, name := range []string{"callback", "throw", "arguments"} {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{"go/tests/oracle/testdata/regexp_replace/" + name + ".a", true, false})
	}
}

// Each mutant builds cleanly and completes without sanitizer diagnostics. Only the
// source-on-Node output decides whether its callback argument construction is correct.
func TestRegExpReplacementNodeMutants(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/regexp_replace/arguments.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	expected := onNode(test, path)
	runtime, readError := os.ReadFile(filepath.Join(repository, "go/compiler/native_runtime/c/regexp_replace.c"))
	if readError != nil {
		test.Fatal(readError)
	}
	programSource := native.C(program)
	for _, mutant := range []struct{ name, old, new string }{
		{"offset off by one", "value.number = (double)offset;", "value.number = (double)offset + 1;"},
		{"groups wrong order", "value = match->elements[j];", "value = match->elements[j == 1 ? 2 : j == 2 ? 1 : j];"},
		{
			"missing named groups argument",
			"adamic_object *groups = match->properties->slots[2].reference;",
			"adamic_object *groups = NULL;",
		},
	} {
		test.Run(mutant.name, func(test *testing.T) {
			test.Parallel()
			if bytes.Count(runtime, []byte(mutant.old)) != 1 {
				test.Fatal("mutation site moved")
			}
			changed := strings.Replace(string(runtime), mutant.old, mutant.new, 1)
			changed = strings.ReplaceAll(
				changed,
				"adamic_regex_replace_callback",
				"adamic_regex_replace_callback_mutant",
			)
			source := changed + "\n" + strings.ReplaceAll(
				programSource,
				"adamic_regex_replace_callback",
				"adamic_regex_replace_callback_mutant",
			)
			binary := filepath.Join(test.TempDir(), "mutant")
			if buildError := native.Build(source, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
				test.Fatal(buildError)
			}
			actual := executeWith(test, []string{"ASAN_OPTIONS=detect_leaks=1:halt_on_error=1"}, binary)
			if actual.exitCode != 0 || len(actual.stderr) != 0 {
				test.Fatalf("mutant failed before the Node comparison: %+v", actual)
			}
			if diff := disagreement(expected, actual); diff == "" {
				test.Fatal("Node did not catch mutant")
			} else {
				test.Log(diff)
			}
		})
	}
}

func TestRegExpReplacementTypeGuardMutants(test *testing.T) {
	test.Parallel()
	runtime, readError := os.ReadFile(filepath.Join(repository, "go/compiler/native_runtime/c/regexp_replace.c"))
	if readError != nil {
		test.Fatal(readError)
	}
	for _, mutant := range []struct{ name, old, new string }{
		{"argument_guard", "if (!accepted)", "if (!accepted && false)"},
		{"group_guard", "if (field == NULL && !rule->optional)", "if (field == NULL && !rule->optional && false)"},
	} {
		test.Run(mutant.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/regexp_replace/"+mutant.name+".a"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			expected := onJavaScriptBackend(test, program)
			if expected.exitCode != 70 || !bytes.Contains(expected.stderr, []byte("does not fit its declared type")) {
				test.Fatalf("guard not exercised: %+v", expected)
			}
			if bytes.Count(runtime, []byte(mutant.old)) != 1 {
				test.Fatal("mutation site moved")
			}
			changed := strings.Replace(string(runtime), mutant.old, mutant.new, 1)
			changed = strings.ReplaceAll(
				changed,
				"adamic_regex_replace_callback",
				"adamic_regex_replace_callback_mutant",
			)
			source := changed + "\n" + strings.ReplaceAll(
				native.C(program),
				"adamic_regex_replace_callback",
				"adamic_regex_replace_callback_mutant",
			)
			binary := filepath.Join(test.TempDir(), "mutant")
			if buildError := native.Build(source, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
				test.Fatal(buildError)
			}
			actual := executeWith(test, []string{"ASAN_OPTIONS=detect_leaks=1:halt_on_error=1"}, binary)
			if actual.exitCode != 0 || len(actual.stderr) != 0 {
				test.Fatalf("mutant failed before comparison: %+v", actual)
			}
			if diff := disagreement(expected, actual); diff == "" {
				test.Fatal("backend comparison did not catch mutant")
			} else {
				test.Log(diff)
			}
		})
	}
}
