package oracle

import (
	"path/filepath"
	"testing"
)

// File is recognized by the receiver a member is called on, never by where the member was declared: a
// program's own value of typeof File, whose members the prelude declares too, runs its own functions.
// Reads: go/tests/oracle/testdata/host_file/receiver.a
func TestFileIsRecognizedByItsReceiver(test *testing.T) {
	test.Parallel()
	fixture := filepath.Join(repository, "go/tests/oracle/testdata/host_file/receiver.a")
	path, absolutePathError := filepath.Abs(fixture)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatalf("Lower: %v", loweredError)
	}
	shared := sharedDirectory(test)
	how := inputRun{directory: filepath.Dir(path)}
	source := onNodeWith(test, how, path)
	want := "mine missing\nmine missing\nclass own\ncannot read no-such-file: no such file\nFailure\nFailure\n"
	if string(source.stdout) != want {
		test.Fatalf("the source on Node: want stdout %q, got %q, stderr %q", want, source.stdout, source.stderr)
	}
	backend := inputBackend(test, how, program, shared)
	if difference := disagreement(source, backend); difference != "" {
		test.Errorf("the JavaScript backend: %s, stdout %q", difference, backend.stdout)
	}
	native, _ := inputNatively(test, how, program, shared)
	if difference := disagreement(source, native); difference != "" {
		test.Errorf("native: %s, stdout %q", difference, native.stdout)
	}
}
