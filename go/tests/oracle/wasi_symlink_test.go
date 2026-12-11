package oracle

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// Exercise the shared syscall adapter and error formatter directly. The Node
// witness also uses Error identity, whose library work is outside this stack.
func wasiEmptySymlinkAgreesWithNode(test *testing.T, index int) {
	if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
		test.Skip("set ADAMIC_ORACLE_WASI=1")
	}
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	path := filepath.Join(root, "go/tests/oracle/testdata/wasi/symlink_empty.a")
	expected := onNodeWith(test, inputRun{}, path)
	if expected.exitCode != 0 || len(expected.stderr) != 0 {
		test.Fatalf("Node witness: %+v", expected)
	}
	source := fmt.Sprintf(`#define _XOPEN_SOURCE 700
#define _POSIX_C_SOURCE 200809L
#include "adamic.h"
#include <errno.h>
#include <dirent.h>
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <time.h>
#include <unistd.h>
#include %q
#include %q
#ifdef SYMLINK_MUTANT
#undef symlink
#endif
int main(void) {
    adamic_start(0, NULL);
    if (symlink("", "adamic-empty-symlink-link") == 0) { return 23; }
    int error = errno;
    adamic_string target = ADAMIC_STRING("");
    adamic_node_fs_raise(&target, error, "symlink");
    adamic_object *thrown = adamic_thrown;
    adamic_string *code = thrown->slots[2].reference;
    adamic_string *message = thrown->slots[1].reference;
    // adamic_node_fs_raise's error has no errno slot, so the number is the runtime's own map,
    // the one node_system_error fills errno with (node_errno.h, #z4a9p9e), never a translation here.
    printf("%%.*s\n%%.0f\n%%.*s -> 'adamic-empty-symlink-link'\n",
           (int)code->length, code->bytes, adamic_node_errno(error),
           (int)message->length, message->bytes);
    adamic_thrown = NULL;
    adamic_release(thrown);
    return 0;
}
`, filepath.Join(root, "go/compiler/native_runtime/c/node_errno.h"),
		filepath.Join(root, "go/compiler/native_runtime/c/node_fs_wasi.h"))
	if index < 2 {
		for _, target := range []string{"", "wasm32-wasi"}[index : index+1] {
			test.Run("control/"+target, func(test *testing.T) {
				test.Parallel()
				binary := filepath.Join(test.TempDir(), "program")
				if buildError := native.Build(
					source,
					binary,
					native_runtime.Options{Target: target},
				); buildError != nil {
					test.Fatal(buildError)
				}
				var actual run
				if target == "" {
					actual = execute(test, binary)
				} else {
					actual = execute(
						test,
						"node",
						"--disable-warning=ExperimentalWarning",
						filepath.Join(repository, "go/tests/oracle/node/wasi.mjs"),
						binary,
					)
				}
				if difference := disagreement(expected, actual); difference != "" {
					test.Fatalf("%s: Node %+v, runtime %+v", difference, expected, actual)
				}
				test.Logf("Node and runtime: stdout %q", actual.stdout)
			})
		}
		return
	}
	mutant := onWasi(test, "#define SYMLINK_MUTANT 1\n"+source)
	if mutant.exitCode != 0 || len(mutant.stderr) != 0 {
		test.Fatalf("mutant must compile and execute cleanly: %+v", mutant)
	}
	if difference := disagreement(expected, mutant); difference != "stdout differs" {
		test.Fatalf("removed-adapter mutant: %q", difference)
	}
	test.Logf("removed-adapter mutant caught by Node comparison: stdout %q", mutant.stdout)
}

func TestWasiEmptySymlinkAgreesWithNode_000(test *testing.T) {
	test.Parallel()
	wasiEmptySymlinkAgreesWithNode(test, 0)
}

func TestWasiEmptySymlinkAgreesWithNode_001(test *testing.T) {
	test.Parallel()
	wasiEmptySymlinkAgreesWithNode(test, 1)
}

func TestWasiEmptySymlinkAgreesWithNode_002(test *testing.T) {
	test.Parallel()
	wasiEmptySymlinkAgreesWithNode(test, 2)
}
