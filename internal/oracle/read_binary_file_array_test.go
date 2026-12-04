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
// Mutant: oracle/adamic.mjs's `new Uint8Array(buffer)` made `new Uint8Array(buffer.buffer, buffer.byteOffset,
// buffer.byteLength)` (read_binary_files.mutants.md, M4).
func TestReadBinaryFileIsAnExactArray(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "small.bin"), []byte{1, 2, 3}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "large.bin"), bytes.Repeat([]byte{7}, 5000), 0o600); err != nil {
		t.Fatal(err)
	}
	runtime, err := filepath.Abs(filepath.Join(repository, "oracle", "adamic.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(directory, "probe.mjs")
	source := "import { readBinaryFile } from " + "'" + (&url.URL{Scheme: "file", Path: runtime}).String() + "';\n" +
		"for (const name of ['small.bin', 'large.bin']) {\n" +
		"\tconst result = readBinaryFile(name);\n" +
		"\tconsole.log(name, result.kind, result.bytes.length, result.bytes.byteOffset, result.bytes.buffer.byteLength, result.bytes.constructor.name);\n" +
		"}\n"
	if err := os.WriteFile(script, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	got := executeInput(t, inputRun{directory: directory}, nil, "node", "--disable-warning=ExperimentalWarning", script)
	want := "small.bin Ok 3 0 3 Uint8Array\nlarge.bin Ok 5000 0 5000 Uint8Array\n"
	if got.exitCode != 0 || string(got.stdout) != want {
		t.Fatalf("exit %d, stdout %q, stderr %q; want exit 0 and %q", got.exitCode, got.stdout, got.stderr, want)
	}
}
