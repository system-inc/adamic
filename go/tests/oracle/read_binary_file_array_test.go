package oracle

import (
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

// readBinaryFile's array owns an exact ArrayBuffer on Node and on the JavaScript backend, as the native array does:
// readFileSync hands back a Buffer that, for a small file, is a view into Node's shared pool, so an array made over
// it would expose someone else's memory through its buffer and a nonzero byteOffset. A file of 3 bytes is in the
// pool and one of 5,000 is past it.
// Mutant: go/tests/oracle/node/adamic.mjs's `new Uint8Array(buffer)` made `new Uint8Array(buffer.buffer,
// buffer.byteOffset, buffer.byteLength)` (read_binary_files.mutants.md, M4).
// Ruling: Adamic.md#modules.read-binary-file.
func TestReadBinaryFileIsAnExactArray(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	if writeError := os.WriteFile(filepath.Join(directory, "small.bin"), []byte{1, 2, 3}, 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	if writeError := os.WriteFile(
		filepath.Join(directory, "large.bin"),
		bytes.Repeat([]byte{7}, 5000),
		0o600,
	); writeError != nil {
		test.Fatal(writeError)
	}
	runtime, absolutePathError := filepath.Abs(filepath.Join(repository, "go", "tests", "oracle", "node", "adamic.mjs"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	script := filepath.Join(directory, "probe.mjs")
	source := "import { readBinaryFile } from '" + (&url.URL{Scheme: "file", Path: runtime}).String() + "';\n" +
		"for (const name of ['small.bin', 'large.bin']) {\n" +
		"\tconst result = readBinaryFile(name);\n" +
		"\tconsole.log(name, result.outcome, result.bytes.length, result.bytes.byteOffset, " +
		"result.bytes.buffer.byteLength, result.bytes.constructor.name);\n" +
		"}\n"
	if writeError := os.WriteFile(script, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	got := executeInput(
		test,
		inputRun{directory: directory},
		nil,
		"node",
		"--disable-warning=ExperimentalWarning",
		script,
	)
	want := "small.bin Success 3 0 3 Uint8Array\nlarge.bin Success 5000 0 5000 Uint8Array\n"
	if got.exitCode != 0 || string(got.stdout) != want {
		test.Fatalf(
			"exit %d, stdout %q, stderr %q; want exit 0 and %q",
			got.exitCode,
			got.stdout,
			got.stderr,
			want,
		)
	}
}
