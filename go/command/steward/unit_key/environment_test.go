package unit_key

import (
	"errors"
	"maps"
	"strings"
	"testing"
)

// errorUnreadable is what a fake file read answers for a path it holds no file for.
var errorUnreadable = errors.New("no such file in the fake")

// filesReader is a readFile for Environment that answers from a table and records each path it was asked for, so no
// test touches the disk. It is made fresh in each test, so its record is the test's alone.
type filesReader struct {
	files map[string]string
	asked []string
}

func (reader *filesReader) read(path string) ([]byte, error) {
	reader.asked = append(reader.asked, path)
	content, held := reader.files[path]
	if !held {
		return nil, errorUnreadable
	}
	return []byte(content), nil
}

// refuseReading is a readFile for a case that must not read any file.
func refuseReading(test *testing.T) func(path string) ([]byte, error) {
	return func(path string) ([]byte, error) {
		test.Errorf("Environment read %s, which only the changed-paths switch's value names", path)
		return nil, errorUnreadable
	}
}

// The hex sha256 of the bytes "hello", and of no bytes.
const (
	helloSha256 = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	emptySha256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

func TestAEnvironmentKeepsOnlyAdamicVariables(test *testing.T) {
	test.Parallel()
	held, environmentError := Environment(map[string]string{
		"PATH":               "/usr/bin",
		"HOME":               "/home/someone",
		"GOFLAGS":            "-mod=mod",
		"ADAMICX":            "no underscore, so not the gate's",
		"adamic_gate_sample": "lowercase is not the gate's",
		"ADAMIC_GATE_SAMPLE": "1",
	}, refuseReading(test))
	if environmentError != nil {
		test.Fatal(environmentError)
	}
	if want := map[string]string{"ADAMIC_GATE_SAMPLE": "1"}; !maps.Equal(held, want) {
		test.Errorf("environment %v, want %v", held, want)
	}
}

func TestAEnvironmentOfNothingIsEmpty(test *testing.T) {
	test.Parallel()
	for _, environment := range []map[string]string{nil, {}, {"PATH": "/usr/bin"}} {
		held, environmentError := Environment(environment, refuseReading(test))
		if environmentError != nil {
			test.Fatal(environmentError)
		}
		if len(held) != 0 {
			test.Errorf("environment %v of %v, want none", held, environment)
		}
	}
}

func TestAEnvironmentKeepsEachClosedSwitchByValue(test *testing.T) {
	test.Parallel()
	for _, name := range []string{
		"ADAMIC_GATE_UNCACHED",
		"ADAMIC_TEST_WASI",
		"ADAMIC_ORACLE_WASI",
		"ADAMIC_GATE_COHERE",
		"ADAMIC_GATE_SAMPLE",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			for _, value := range []string{"1", "", "some other value"} {
				held, environmentError := Environment(map[string]string{name: value}, refuseReading(test))
				if environmentError != nil {
					test.Fatalf("%s=%q: %v", name, value, environmentError)
				}
				if want := map[string]string{name: value}; !maps.Equal(held, want) {
					test.Errorf("environment %v, want %v", held, want)
				}
			}
		})
	}
}

func TestAEnvironmentKeepsTheChangedSwitchAsTheHashOfTheFilesContents(test *testing.T) {
	test.Parallel()
	reader := &filesReader{files: map[string]string{"/run/changed.txt": "hello"}}
	held, environmentError := Environment(map[string]string{
		"ADAMIC_GATE_CHANGED": "/run/changed.txt",
		"ADAMIC_GATE_SAMPLE":  "1",
	}, reader.read)
	if environmentError != nil {
		test.Fatal(environmentError)
	}
	want := map[string]string{"ADAMIC_GATE_CHANGED": helloSha256, "ADAMIC_GATE_SAMPLE": "1"}
	if !maps.Equal(held, want) {
		test.Errorf("environment %v, want %v", held, want)
	}
	if len(reader.asked) != 1 || reader.asked[0] != "/run/changed.txt" {
		test.Errorf("files read %v, want only /run/changed.txt", reader.asked)
	}
}

func TestAEnvironmentHashesAnEmptyChangedFile(test *testing.T) {
	test.Parallel()
	reader := &filesReader{files: map[string]string{"/run/changed.txt": ""}}
	held, environmentError := Environment(map[string]string{"ADAMIC_GATE_CHANGED": "/run/changed.txt"}, reader.read)
	if environmentError != nil {
		test.Fatal(environmentError)
	}
	if got := held["ADAMIC_GATE_CHANGED"]; got != emptySha256 {
		test.Errorf("changed switch %q, want the hash of no bytes, %s", got, emptySha256)
	}
}

func TestAEnvironmentValuesTheChangedSwitchByContentsAndNeverByPath(test *testing.T) {
	test.Parallel()
	reader := &filesReader{files: map[string]string{
		"/run/one/changed.txt": "hello",
		"/run/two/changed.txt": "hello",
		"/run/three/other.txt": "different contents",
	}}
	valueOf := func(path string) string {
		held, environmentError := Environment(map[string]string{"ADAMIC_GATE_CHANGED": path}, reader.read)
		if environmentError != nil {
			test.Fatal(environmentError)
		}
		return held["ADAMIC_GATE_CHANGED"]
	}
	if first, second := valueOf("/run/one/changed.txt"), valueOf("/run/two/changed.txt"); first != second {
		test.Errorf("two paths holding the same contents valued %s and %s", first, second)
	}
	// The same path read again after its file changed is a different value: the file is read, never remembered.
	before := valueOf("/run/one/changed.txt")
	reader.files["/run/one/changed.txt"] = "different contents"
	if after := valueOf("/run/one/changed.txt"); after == before {
		test.Errorf("the same path with other contents valued %s both times", after)
	}
	if one, three := valueOf("/run/one/changed.txt"), valueOf("/run/three/other.txt"); one != three {
		test.Errorf("two paths holding the same contents, a path changed to match, valued %s and %s", one, three)
	}
}

func TestAEnvironmentRefusesAnUnreadableChangedFileNamingTheSwitchAndThePath(test *testing.T) {
	test.Parallel()
	reader := &filesReader{files: map[string]string{}}
	held, environmentError := Environment(map[string]string{"ADAMIC_GATE_CHANGED": "/run/missing.txt"}, reader.read)
	if environmentError == nil {
		test.Fatalf("Environment held %v for a changed-paths file it couldn't read, want an error", held)
	}
	if held != nil {
		test.Errorf("environment %v beside an error, want none", held)
	}
	for _, named := range []string{"ADAMIC_GATE_CHANGED", "/run/missing.txt"} {
		if !strings.Contains(environmentError.Error(), named) {
			test.Errorf("error %q doesn't name %s", environmentError, named)
		}
	}
	if !errors.Is(environmentError, errorUnreadable) {
		test.Errorf("error %q doesn't wrap the read's own error", environmentError)
	}
}

func TestAEnvironmentRefusesASwitchOutsideTheClosedSetNamingIt(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"ADAMIC_GATE_UNKNOWN", "ADAMIC_", "ADAMIC_GATE_SAMPLES", "ADAMIC_GATE_CHANGED_AT"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			held, environmentError := Environment(map[string]string{
				"ADAMIC_GATE_SAMPLE": "1",
				name:                 "1",
			}, refuseReading(test))
			if environmentError == nil {
				test.Fatalf("Environment held %v with the switch %s outside the closed set, want an error", held, name)
			}
			if held != nil {
				test.Errorf("environment %v beside an error, want none", held)
			}
			if !strings.Contains(environmentError.Error(), "switch "+name+" ") {
				test.Errorf("error %q doesn't name the switch %s", environmentError, name)
			}
		})
	}
}
