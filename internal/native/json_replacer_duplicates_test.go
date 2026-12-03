package native

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native_runtime"
)

func TestJSONReplacerDuplicatesRecordMutant(test *testing.T) {
	test.Parallel()
	jsonReplacerDedupMutant(test, "records_json_replacer_duplicates")
}

func TestJSONReplacerDuplicatesObjectMutant(test *testing.T) {
	test.Parallel()
	jsonReplacerDedupMutant(test, "json_replacer_duplicates_object")
}

func jsonReplacerDedupMutant(test *testing.T, fixture string) {
	test.Helper()
	path, err := filepath.Abs("../oracle/testdata/" + fixture + ".a")
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := load.Load([]string{path})
	if err != nil {
		test.Fatal(err)
	}
	program, err := lower.Lower(test.Context(), loaded)
	if err != nil {
		test.Fatal(err)
	}
	source := C(program)
	runner, err := filepath.Abs("../../oracle/node.mjs")
	if err != nil {
		test.Fatal(err)
	}
	want := jsonReplacerRun(test, "node", "--disable-warning=ExperimentalWarning", runner, path)
	files, err := native_runtime.ReadRuntime(native_runtime.Sources, "c")
	if err != nil {
		test.Fatal(err)
	}
	before := "if (adamic_string_equal(key, w->keys[previous]))"
	changed := false
	kept := files[:0]
	for _, file := range files {
		if file.Name == "node_host.c" && !strings.Contains(source, "#define ADAMIC_NODE_HOST 1\n") {
			continue
		}
		if file.Name == "regexp_replace.c" && !strings.Contains(source, "#define ADAMIC_REGEXP_REPLACE_CALLBACK 1\n") {
			continue
		}
		if file.Name == "json_stringify.c" {
			content := string(file.Contents)
			if strings.Count(content, before) != 1 {
				test.Fatal("dedup mutant needs exactly one site")
			}
			file.Contents = []byte(
				strings.Replace(content, before, "if (false && adamic_string_equal(key, w->keys[previous]))", 1),
			)
			changed = true
		}
		kept = append(kept, file)
	}
	if !changed {
		test.Fatal("mutant did not change runtime")
	}
	compiler, err := exec.LookPath("clang")
	if err != nil {
		test.Fatal(err)
	}
	version, err := exec.CommandContext(test.Context(), compiler, "--version").CombinedOutput()
	if err != nil {
		test.Fatal(err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		test.Fatal(err)
	}
	flags := native_runtime.SourceFlags(source, native_runtime.Options{Sanitize: true})
	library, err := native_runtime.CachedRuntime(
		kept,
		flags,
		compiler,
		string(version),
		filepath.Join(cache, "adamic", "json-replacer-mutants"),
	)
	if err != nil {
		test.Fatal(err)
	}
	directory := test.TempDir()
	main := filepath.Join(directory, "main.c")
	binary := filepath.Join(directory, "mutant")
	if writeError := os.WriteFile(main, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	arguments := append(append([]string{}, flags...), "-I", filepath.Dir(library), main, "-o", binary)
	arguments = append(arguments, native_runtime.RuntimeLinkFlags(library)...)
	arguments = append(arguments, "-lm")
	if output, combinedOutputError := exec.CommandContext(
		test.Context(),
		compiler,
		arguments...,
	).CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("mutant compile: %v\n%s", combinedOutputError, output)
	}
	got := jsonReplacerRun(test, binary)
	if bytes.Equal(got, want) {
		test.Fatalf("dedup mutant survived: %q", got)
	}
	if !bytes.Contains(got, []byte(`"a":"oneone","a":"oneone"`)) {
		test.Fatalf("unexpected mutant output: %q", got)
	}
	test.Logf("skipped dedup caught by Node stdout; clean ASan/UBSan/leaks; mutant %q; Node %q", got, want)
}

// Use the existing record harness observation path, avoiding a dependency on
// c-portability's test-only portabilityRun helper.
func jsonReplacerRun(test *testing.T, name string, arguments ...string) []byte {
	test.Helper()
	stdout, stderr, recordRunError := recordRun(name, arguments...)
	if recordRunError != nil || stderr != "" {
		test.Fatalf("%s: %v\n%s", name, recordRunError, stderr)
	}
	return []byte(stdout)
}
