package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

const memoryExamples = "go/tests/oracle/testdata/memory_examples/"

// Each example owns its differential and documentation checks in one bounded test.
func checkMemoryExample(test *testing.T, name, output string) {
	test.Helper()
	path := memoryExamples + name + ".a"
	registered := false
	for _, fixture := range fixtures {
		if fixture.path == path && fixture.lowers && !fixture.checked {
			registered = true
		}
	}
	if !registered {
		test.Fatalf("%s is not registered with the Node oracle", path)
	}
	absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	result := onNode(test, absolute)
	if result.exitCode != 0 || string(result.stdout) != output || len(result.stderr) != 0 {
		test.Fatalf("Node: exit %d stdout %q stderr %q", result.exitCode, result.stdout, result.stderr)
	}
	checkRuntimeWitness(test, "memory_examples/"+name+".a")
	program, loweredError := lowered(test, absolute)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	// Rebuild the documented counts even when ordinary oracle observations are cached.
	binary := filepath.Join(test.TempDir(), "counted")
	if buildError := native.Build(native.C(program), binary, native_runtime.Options{Count: true}); buildError != nil {
		test.Fatal(buildError)
	}
	command, arguments := pinnedStack(binary)
	counted := execute(test, command, arguments...)
	match := leak_check.CountsLine.FindSubmatch(counted.stderr)
	if counted.exitCode != 0 || match == nil {
		test.Fatalf("counted exit %d: %s", counted.exitCode, counted.stderr)
	}
	cells := []string{
		path,
		string(match[1]),
		string(match[2]),
		string(match[3]),
		string(match[4]),
		string(match[5]),
		string(match[6]),
	}
	row := "| " + strings.Join(cells, " | ") + " |"
	document, readError := os.ReadFile(filepath.Join(repository, "documentation/memory.md"))
	if readError != nil {
		test.Fatal(readError)
	}
	section := strings.SplitN(string(document), "## Worked examples\n", 2)
	if len(section) != 2 {
		test.Fatal("missing Worked examples")
	}
	worked := strings.SplitN(section[1], "## Counting\n", 2)[0]
	measured := 0
	for _, line := range strings.Split(worked, "\n") {
		if slices.Equal(tableRowCells(line), cells) {
			measured++
		}
	}
	if measured != 1 {
		test.Errorf("documentation/memory.md must contain exactly one measured row, found %d:\n%s", measured, row)
	}
	test.Log(row)
}

// tableRowCells is a markdown table row's cells, each trimmed, or nil for a line that isn't a row, so a row is read by
// what its cells say however the formatter pads them to align the columns.
func tableRowCells(line string) []string {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "|") || !strings.HasSuffix(trimmed, "|") || len(trimmed) < 2 {
		return nil
	}
	cells := strings.Split(trimmed[1:len(trimmed)-1], "|")
	for index, cell := range cells {
		cells[index] = strings.TrimSpace(cell)
	}
	return cells
}

func checkMemoryExampleRefusal(test *testing.T, name, output, reason string) {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, memoryExamples, "refused", name+".a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	result := onNode(test, path)
	if result.exitCode != 0 || string(result.stdout) != output || len(result.stderr) != 0 {
		test.Fatalf("Node: exit %d stdout %q stderr %q", result.exitCode, result.stdout, result.stderr)
	}
	program, loweredError := lowered(test, path)
	if loweredError == nil {
		checkGraphAdmission(test, path, program)
		return
	}
	var refused *lower.Refused
	if !errors.As(loweredError, &refused) ||
		!strings.Contains(loweredError.Error(), "adamic/cycle-capable") ||
		!strings.Contains(loweredError.Error(), reason) {
		test.Fatalf("want cycle refusal naming %q, got %v", reason, loweredError)
	}
	test.Logf("Node stdout %q; %v", result.stdout, loweredError)
}

func TestMemoryExampleList(test *testing.T) {
	test.Parallel()
	checkMemoryExample(test, "list", "6\n12\n")
}

func TestMemoryExampleTree(test *testing.T) {
	test.Parallel()
	checkMemoryExample(test, "tree", "6\n")
}

func TestMemoryExampleClosures(test *testing.T) {
	test.Parallel()
	checkMemoryExample(test, "closures", "7 9\n3\n")
}

func TestMemoryExampleRegions(test *testing.T) {
	test.Parallel()
	checkMemoryExample(test, "regions", "18\n")
}

func TestMemoryExampleStrings(test *testing.T) {
	test.Parallel()
	checkMemoryExample(test, "strings", "160 129 x !\n")
}

func TestMemoryExampleRefusedTree(test *testing.T) {
	test.Parallel()
	checkMemoryExampleRefusal(test, "tree", "6\n", "Tree.parent")
}

func TestMemoryExampleRefusedClosure(test *testing.T) {
	test.Parallel()
	checkMemoryExampleRefusal(test, "closure", "3\n", "'countdown'")
}
