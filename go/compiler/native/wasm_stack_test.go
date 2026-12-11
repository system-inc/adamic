package native

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/internal/wasitest"
)

// stackOverflowWords is how many 32-bit words stackOverflowProgram's table holds, each stackOverflowWord: 512 KiB of
// initialised static data, twice what its deep recursion needs and four times the stack.
const (
	stackOverflowWords = 131072
	stackOverflowWord  = 0x5a5a5a5a
)

// stackOverflowProgram recurses without ADAMIC_CHECK_STACK, as runtime C does, 2 KiB a frame: 128 frames, 256 KiB,
// twice the 128 KiB stack, or 8 frames, 16 KiB, when it's given an argument. Then it prints its table's checksum. The
// depth comes from argc, so clang can't know it, and each frame's buffer is volatile and read again after the call
// below it returns, so clang can't shrink, merge or flatten the frames. With the stack above the data, the frames run
// down into the table, writing zeros, and the checksum comes out wrong; with the stack first, they run below address 0
// and the module traps. The line goes out through write and the program leaves through _Exit, so nothing after the
// recursion reads libc's stdio or malloc state, which an overflow above the data writes over too: the wrong checksum
// is that layout's one outcome, never a second fault that could read as the trap.
const stackOverflowProgram = `#define _POSIX_C_SOURCE 200809L

#include <stdint.h>
#include <stdlib.h>
#include <unistd.h>

#define WORDS1 0x5a5a5a5au,
#define WORDS4 WORDS1 WORDS1 WORDS1 WORDS1
#define WORDS16 WORDS4 WORDS4 WORDS4 WORDS4
#define WORDS64 WORDS16 WORDS16 WORDS16 WORDS16
#define WORDS256 WORDS64 WORDS64 WORDS64 WORDS64
#define WORDS1024 WORDS256 WORDS256 WORDS256 WORDS256
#define WORDS4096 WORDS1024 WORDS1024 WORDS1024 WORDS1024
#define WORDS16384 WORDS4096 WORDS4096 WORDS4096 WORDS4096
#define WORDS65536 WORDS16384 WORDS16384 WORDS16384 WORDS16384

static volatile uint32_t table[131072] = {WORDS65536 WORDS65536};

__attribute__((noinline)) static uint32_t descend(int depth) {
	volatile unsigned char frame[2048];
	for (size_t index = 0; index < sizeof frame; index++) {
		frame[index] = 0;
	}
	if (depth == 0) {
		return frame[0];
	}
	return descend(depth - 1) + frame[(size_t)depth % sizeof frame];
}

int main(int argc, char **argv) {
	(void)argv;
	unsigned long long sum = descend(argc > 1 ? 8 : 128);
	for (size_t index = 0; index < sizeof table / sizeof table[0]; index++) {
		sum += table[index];
	}
	char digits[20];
	size_t count = 0;
	do {
		digits[count++] = (char)('0' + sum % 10);
		sum /= 10;
	} while (sum != 0);
	char line[40] = "checksum ";
	size_t length = 9;
	while (count > 0) {
		line[length++] = digits[--count];
	}
	line[length++] = '\n';
	_Exit(write(1, line, length) == (ssize_t)length ? 0 : 1);
}
`

// A wasm32 command whose C recurses past its stack without ADAMIC_CHECK_STACK, as the runtime's regex compiler does on
// deep nesting, traps out of bounds and never prints: WasiLinkFlags puts the stack first, below the data, so running
// past it reaches address 0 rather than the program's static data. Linked with the flags WasiLinkFlags gives a
// command, called rather than copied, and run under node:wasi by run.mjs, with observeWASI's 30 s deadline, so a
// hang fails here. The shallow control run prints the true checksum, so the overflow's missing line is the trap's.
// Mutant (wasm_stack.mutants.md): --stack-first dropped from WasiLinkFlags, and the overflow prints a wrong checksum.
func TestWasiStackOverflowTraps(test *testing.T) {
	test.Parallel()
	sysroot := wasitest.Require(test, "ADAMIC_TEST_WASI")
	for _, tool := range []string{wasiCompiler(), "node"} {
		if _, pathError := toolchain.Path(tool); pathError != nil {
			test.Fatalf("WASI toolchain missing: %s: %v", tool, pathError)
		}
	}
	// The toolchain is pinned: a clang other than wasi-sdk 27's fails here, by name, rather than skipping.
	if _, wasiClangError := native_runtime.WasiClang(); wasiClangError != nil {
		test.Fatal(wasiClangError)
	}
	repository, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	scratch := test.TempDir()
	source := filepath.Join(scratch, "overflow.c")
	writeWasiFile(test, source, stackOverflowProgram)
	module := filepath.Join(scratch, "overflow.wasm")
	// run.mjs reads __stack_low for its canary; exporting it moves nothing in the layout.
	arguments := append(
		wasiFlags(sysroot),
		native_runtime.WasiLinkFlags(native_runtime.Options{Target: "wasm32-wasi"})...,
	)
	arguments = append(arguments, "-Wl,--export=__stack_low", source, "-o", module)
	if output, combinedOutputError := toolchain.Command(
		wasiCompiler(),
		arguments...,
	).CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("WASI link: %v\n%s", combinedOutputError, output)
	}
	runner := filepath.Join(repository, "go/compiler/native/wasm/run.mjs")
	control := observeWasi(test, scratch, "node", "--disable-warning=ExperimentalWarning", runner, module, "shallow")
	if want := fmt.Sprintf(
		"checksum %d\n",
		uint64(stackOverflowWords)*stackOverflowWord,
	); control.exit != 0 || string(control.stdout) != want || len(control.stderr) != 0 {
		test.Fatalf(
			"shallow control: exit=%d stdout=%q stderr=%q, want exit 0 and %q",
			control.exit,
			control.stdout,
			control.stderr,
			want,
		)
	}
	overflow := observeWasi(test, scratch, "node", "--disable-warning=ExperimentalWarning", runner, module)
	if overflow.exit == 0 ||
		strings.Contains(string(overflow.stdout), "checksum") ||
		!strings.Contains(strings.ToLower(string(overflow.stderr)), "out of bounds") {
		test.Fatalf(
			"an unchecked overflow past the stack: exit=%d stdout=%q stderr=%q, want a nonzero exit, no checksum and an out-of-bounds trap",
			overflow.exit,
			overflow.stdout,
			overflow.stderr,
		)
	}
}
