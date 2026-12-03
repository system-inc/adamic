package oracle

import (
	"path/filepath"
	"strings"
	"testing"
)

// Like the runtime-stop fixtures in library_intl_test.go, this stays outside the
// ordinary fixture and counts tables. Both backends print untouched errors, then stop
// at the name write, before Node prints its newly enumerable name.
const jsonNamedErrorsFixture = "internal/oracle/testdata/json_errors_named/named.a"

// Restoring Object.assign(new Error(message), {name}) reds type_error,
// range_error and library_type_error. The library row reaches toPrimitiveTypeError.
func TestJSONNamedErrorsJavaScript(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, jsonNamedErrorsFixture))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	truth := onNode(test, path)
	backend := onJavaScriptBackend(test, program)
	if truth.exitCode != 0 || len(truth.stderr) != 0 {
		test.Fatalf(
			"source exit %d stderr %q; backend exit %d stderr %q",
			truth.exitCode,
			truth.stderr,
			backend.exitCode,
			backend.stderr,
		)
	}
	want := []string{`{"marker":1}`, "{}", "{}", "{}", "{}", `{"name":"Changed"}`}
	names := []string{"object", "type_error", "range_error", "error", "library_type_error", "renamed_type_error"}
	sourceLines := strings.Split(strings.TrimSuffix(string(truth.stdout), "\n"), "\n")
	backendLines := strings.Split(strings.TrimSuffix(string(backend.stdout), "\n"), "\n")
	if len(sourceLines) != len(want) || len(backendLines) != len(want)-1 {
		test.Fatalf("want %d rows; source stdout %q, backend stdout %q", len(want), truth.stdout, backend.stdout)
	}
	for index, name := range names {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			if sourceLines[index] != want[index] {
				test.Fatalf("Node printed %q, want %q", sourceLines[index], want[index])
			}
			if index < len(backendLines) && backendLines[index] != sourceLines[index] {
				test.Fatalf("Node printed %q, backend printed %q", sourceLines[index], backendLines[index])
			}
		})
	}
	stop := run{
		stdout:   []byte(strings.Join(want[:len(want)-1], "\n") + "\n"),
		stderr:   []byte(jsonErrorWritten),
		exitCode: 70,
	}
	if difference := disagreement(stop, backend); difference != "" {
		test.Errorf("%s: source stdout %q, backend stdout %q", difference, truth.stdout, backend.stdout)
	}
}

func TestJSONNamedErrorsNativeStop(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, jsonNamedErrorsFixture))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	want := run{stdout: []byte("{\"marker\":1}\n{}\n{}\n{}\n{}\n"), stderr: []byte(jsonErrorWritten), exitCode: 70}
	for _, backend := range []string{"sanitized", "release"} {
		test.Run(backend, func(test *testing.T) {
			test.Parallel()
			var got run
			if backend == "sanitized" {
				got, _ = natively(test, program)
			} else {
				got = released(test, program)
			}
			if difference := disagreement(want, got); difference != "" {
				test.Fatalf("%s: exit %d stdout %q stderr %q", difference, got.exitCode, got.stdout, got.stderr)
			}
		})
	}
}
