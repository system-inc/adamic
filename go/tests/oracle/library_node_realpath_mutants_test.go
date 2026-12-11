package oracle

import (
	"bytes"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// Mutants remain valid C and must finish cleanly. Only their output differs from
// the same fixture's Node truth, not a compiler diagnostic or sanitizer failure.
func realpathMutant(test *testing.T, fixture string, change func(*ir.Program, string) string) {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join("testdata/host_realpath", fixture))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	cwd := realpathDirectory(test)
	loader, loaderPathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/node/node.mjs"))
	if loaderPathError != nil {
		test.Fatal(loaderPathError)
	}
	truth := realpathRun(test, cwd, "node", "--disable-warning=ExperimentalWarning", loader, path)
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	original := native.C(program)
	source := change(program, original)
	if source == original {
		test.Fatal("mutant changed nothing")
	}
	binary := filepath.Join(test.TempDir(), "mutant")
	if buildError := native.Build(source, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	got := realpathRun(test, cwd, binary)
	if truth.exitCode != 0 || got.exitCode != 0 || len(truth.stderr) != 0 || len(got.stderr) != 0 {
		test.Fatalf("must finish sanitizer-clean: Node %+v mutant %+v", truth, got)
	}
	if bytes.Equal(truth.stdout, got.stdout) {
		test.Fatal("mutant survived Node comparison")
	}
	test.Logf("caught by stdout: Node %q; mutant %q", truth.stdout, got.stdout)
}

func TestHostRealpathMutantMissingThrow(test *testing.T) {
	test.Parallel()
	realpathMutant(test, "closure.a", func(_ *ir.Program, source string) string {
		return regexp.MustCompile(`if \((\w+) == NULL\) \{ adamic_fs_file_realpath_error\([^;]+; \}`).ReplaceAllString(
			source,
			`if ($1 == NULL) { $1 = adamic_decode_utf8((const unsigned char *)"not thrown", 10); }`,
		)
	})
}
func TestHostRealpathMutantClosureIdentity(test *testing.T) {
	test.Parallel()
	realpathMutant(test, "closure.a", func(program *ir.Program, _ string) string {
		target, held := -1, -1
		for index, function := range program.Functions {
			if function.Source.Role == "host_realpath" {
				target = index
			}
		}
		for index, local := range program.Locals {
			if local.Global && local.Name == "host_realpath_value" {
				held = index
			}
		}
		if target < 0 || held < 0 {
			test.Fatal("missing canonical host closure")
		}
		mutateStringExpressions(reflect.ValueOf(program).Elem(), func(value ir.Expression) ir.Expression {
			if read, ok := value.(ir.Read); ok && read.Local == held {
				return ir.MakeClosure{Function: target}
			}
			return value
		})
		return native.C(program)
	})
}
func TestHostRealpathMutantUnresolvedInput(test *testing.T) {
	test.Parallel()
	realpathMutant(test, "paths.a", func(program *ir.Program, _ string) string {
		mutateStringExpressions(reflect.ValueOf(program).Elem(), func(value ir.Expression) ir.Expression {
			if call, ok := value.(ir.NodeFsFile); ok && call.Operation == "host_realpath" {
				return call.Arguments[0]
			}
			return value
		})
		return native.C(program)
	})
}
func TestHostRealpathMutantLexicalSymlink(test *testing.T) {
	test.Parallel()
	realpathMutant(test, "paths.a", func(_ *ir.Program, source string) string {
		lexical := strings.ReplaceAll(source, "adamic_host_realpath(", "realpath_lexical_mutant(")
		const helper = `
static adamic_string *realpath_lexical_mutant(const adamic_string *path) {
 if (path->length > 0 && path->bytes[0] == '/') { return adamic_fs_file_host_join(1, (adamic_string *const[]){(adamic_string *)path}); }
 adamic_string *cwd = adamic_host_cwd();
 adamic_string *result = adamic_fs_file_host_join(2, (adamic_string *const[]){cwd, (adamic_string *)path});
 adamic_release(cwd);
 return result;
}
`
		return strings.Replace(lexical, `#include "adamic.h"`, `#include "adamic.h"`+helper, 1)
	})
}
