package native

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

const assignByteStore = "  adamic_object_field_types(target)[adamic_slot_index(target, slot)] = adamic_object_field_type(source, index);"

func objectAssignBytesBinary(test *testing.T, mutant string) string {
	test.Helper()
	library, readError := os.ReadFile("../native_runtime/c/library_object.c")
	if readError != nil {
		test.Fatal(readError)
	}
	source := string(library)
	start := strings.Index(source, "void adamic_object_assign(")
	if start < 0 {
		test.Fatal("assign function missing")
	}
	end := strings.Index(source[start:], "\n}\n")
	if end < 0 {
		test.Fatal("assign function end missing")
	}
	// Keep the real store body, renamed so the archive supplies its other helpers.
	source = "#include \"adamic.h\"\n#include <stdio.h>\n#include <stdlib.h>\n#include <string.h>\n" +
		source[start:start+end+3]
	if mutant != "" {
		if strings.Count(source, assignByteStore) != 1 {
			test.Fatal("assign byte-store seam changed")
		}
		replacement := "  /* mutant: leave the target's old representation byte */"
		if mutant == "raw" {
			replacement = "  adamic_object_field_types(target)[adamic_slot_index(target, slot)] = adamic_object_field_types(source)[index];"
		}
		source = strings.Replace(source, assignByteStore, replacement, 1)
	}
	source = strings.ReplaceAll(source, "adamic_object_assign(", "probe_adamic_object_assign(")
	provider, readError := os.ReadFile("../native_runtime/c/json_objects.c")
	if readError != nil {
		test.Fatal(readError)
	}
	source += "\n" +
		strings.ReplaceAll(string(provider), "adamic_json_stringify_objects(", "probe_adamic_json_stringify_objects(")
	harness, readError := os.ReadFile("testdata/object-assign-bytes/harness.c")
	if readError != nil {
		test.Fatal(readError)
	}
	binary := filepath.Join(test.TempDir(), "assign-bytes")
	if buildError := Build(
		source+"\n"+string(harness),
		binary,
		native_runtime.Options{Sanitize: true},
	); buildError != nil {
		test.Fatal(buildError)
	}
	return binary
}

func TestObjectAssignCopiesRepresentationBytes(test *testing.T) {
	test.Parallel()
	binary := objectAssignBytesBinary(test, "")
	for _, each := range []struct{ name, want string }{
		{"null", "12 {\"b\":null}\n"}, {"undefined", "13 {}\n"},
		{"sentinel", "3 {\"b\":\"7\"}\n"}, {"zero", "0\n"},
	} {
		test.Run(each.name, func(test *testing.T) {
			test.Parallel()
			stdout, stderr, exit := jsonObjectsRuntimeRun(test, binary, each.name)
			if exit != 0 || stdout != each.want || stderr != "" {
				test.Fatalf("exit %d stdout %q stderr %q; want %q", exit, stdout, stderr, each.want)
			}
		})
	}
}

// Dropping the byte store reds TestObjectAssignCopiesRepresentationBytes/null
// and /undefined. A raw-byte copy reds /sentinel, where the interpreting read must normalize it.
func TestObjectAssignRepresentationByteMutants(test *testing.T) {
	test.Parallel()
	for _, variant := range []string{"drop", "raw"} {
		test.Run(variant, func(test *testing.T) {
			test.Parallel()
			binary := objectAssignBytesBinary(test, variant)
			modes := []string{"null", "undefined"}
			if variant == "raw" {
				modes = []string{"sentinel"}
			}
			for _, mode := range modes {
				stdout, stderr, exit := jsonObjectsRuntimeRun(test, binary, mode)
				if exit != 3 || stdout != "" || stderr != "" {
					test.Fatalf(
						"%s/%s must fail its byte assertion: exit %d stdout %q stderr %q",
						variant,
						mode,
						exit,
						stdout,
						stderr,
					)
				}
				test.Logf("TestObjectAssignCopiesRepresentationBytes/%s reds with %s", mode, variant)
			}
		})
	}
}
