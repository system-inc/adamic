package native

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// Count is checked in the linked runtime itself, not merely in a comparison of keys. Build an
// uncounted library first: a key missing ADAMIC_COUNT would reuse it and silently lose the report.
func TestRuntimeCacheKeepsCountFlags(test *testing.T) {
	test.Parallel()
	const source = "int main(void) { return 0; }\n"
	for _, count := range []bool{false, true, false} {
		binary := filepath.Join(test.TempDir(), "main")
		if buildError := Build(source, binary, native_runtime.Options{Count: count}); buildError != nil {
			test.Fatal(buildError)
		}
		output, combinedOutputError := exec.Command(binary).CombinedOutput()
		if combinedOutputError != nil {
			test.Fatalf("run: %v\n%s", combinedOutputError, output)
		}
		want := ""
		if count {
			want = "adamic: counts: allocations 0 frees 0 retains 0 releases 0 peak 0 regions 0\n"
		}
		if string(output) != want {
			test.Errorf("count %v: got %q, want %q", count, output, want)
		}
	}
}
