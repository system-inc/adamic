package oracle

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

func TestStackReservationMeasuresArgv(test *testing.T) { test.Parallel(); reservationProbe(test, true) }
func TestStackReservationMeasuresEnvironment(test *testing.T) {
	test.Parallel()
	reservationProbe(test, false)
}

// Linux cannot exec macOS's above-quarter argv layouts. A deterministic constructor probe
// exercises that reservation with real strings and a controlled initial frame and soft limit.
func reservationProbe(test *testing.T, argv bool) {
	test.Helper()
	runtimeDirectory, absolutePathError := filepath.Abs(filepath.Join(repository, "go/compiler/native_runtime/c"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	source, readError := os.ReadFile(filepath.Join(runtimeDirectory, "stack.c"))
	if readError != nil {
		test.Fatal(readError)
	}
	// For the build's triple, as every native compile names it (#5xsd2ha).
	target, resolveTargetError := native_runtime.ResolveTarget(native_runtime.Options{})
	if resolveTargetError != nil {
		test.Fatal(resolveTargetError)
	}
	for _, mutant := range []bool{false, true} {
		body := string(source)
		if mutant {
			body = strings.Replace(body, "arguments = measured;", "arguments = size / 4;", 1)
		}
		list := "NULL, values"
		if argv {
			list = "values, NULL"
		}
		harness := `#include <sys/resource.h>
#include <stdint.h>
#include <stdlib.h>
static char storage[2 << 20];
static int stack_rlimit(int resource, struct rlimit *limit) { (void)resource; limit->rlim_cur = 1 << 20; return 0; }
#define getrlimit stack_rlimit
#define __builtin_frame_address(depth) ((void *)storage)
#define __attribute__(attributes)
` + body + fmt.Sprintf(`
_Noreturn void adamic_panic(const char *message, size_t length) { (void)message; (void)length; exit(70); }
int main(void) {
 char *values[] = {storage + (600 << 10), NULL};
 find_stack_limit(1, %s);
 uintptr_t expected = (uintptr_t)storage - (1 << 20) + (600 << 10) + 1 + ABOVE_STRINGS + (128 << 10);
 return adamic_stack_limit == expected ? 0 : 1;
}
`, list)
		directory := test.TempDir()
		path := filepath.Join(directory, "probe.c")
		binary := filepath.Join(directory, "probe")
		if writeError := os.WriteFile(path, []byte(harness), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
		boundedContext, command := bounded(
			test,
			"clang",
			"--target="+target.Target,
			"-std=c11",
			"-Wall",
			"-Wextra",
			"-Werror",
			"-pedantic",
			"-I",
			runtimeDirectory,
			path,
			"-o",
			binary,
		)
		command.Env = toolchain.Environment()
		if stdout, stderr, captureError := child_guard.Capture(boundedContext, command); captureError != nil {
			test.Fatalf("compile mutant=%v: %v\n%s%s", mutant, captureError, stdout, stderr)
		}
		got := execute(test, binary)
		if !mutant && got.exitCode != 0 {
			test.Fatalf("measured reservation missing: %+v", got)
		}
		if mutant && got.exitCode != 1 {
			test.Fatalf("quarter-only mutant escaped: %+v", got)
		}
		if mutant {
			test.Log("quarter-only reservation mutant caught: exit 1")
		}
	}
}
