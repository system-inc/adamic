package native

import (
	"context"
	"fmt"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Both expression and array initializer contexts must preserve every byte and the terminator.
func TestLongCNames(test *testing.T) {
	test.Parallel()
	value := strings.Repeat("n", longestLiteral+1)
	checkLongCNames(test, value, cString(value), cArray(value))
}

func TestLongCNamesKeepUnsignedBytes(test *testing.T) {
	test.Parallel()
	value := strings.Repeat("é", longestLiteral)
	checkLongCNames(test, value, cString(value), cArray(value))
}

func checkLongCNames(test *testing.T, value, expression, initializer string) {
	test.Helper()
	directory := test.TempDir()
	source := fmt.Sprintf(`#include <stdio.h>
#include <string.h>
static const char message[] = %s;
static const char *name = %s;
int main(void) {
 const char *local = %s;
 if (sizeof message != %d || message[sizeof message - 1] != 0 || memcmp(message, name, sizeof message) || memcmp(message, local, sizeof message)) return 1;
 return fwrite(message, 1, sizeof message - 1, stdout) != sizeof message - 1;
}
`, initializer, expression, expression, len(value)+1)
	path := filepath.Join(directory, "names.c")
	if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	binary := filepath.Join(directory, "names")
	command := exec.CommandContext(
		test.Context(),
		"clang",
		"-std=c11",
		"-Wall",
		"-Wextra",
		"-Werror",
		"-pedantic",
		path,
		"-o",
		binary,
	)
	if stdout, stderr, captureError := child_guard.Capture(
		test_deadline.Context(test),
		command,
	); captureError != nil {
		test.Fatalf("compile: %v\n%s%s", captureError, stdout, stderr)
	}
	output, stderr, captureError := child_guard.Capture(
		test_deadline.Context(test),
		exec.CommandContext(test.Context(), binary),
	)
	if captureError != nil || string(output) != value {
		test.Fatalf(
			"name bytes differ: exit %v, got %d bytes, want %d\n%s",
			captureError,
			len(output),
			len(value),
			stderr,
		)
	}
}

// Inspect before clang so an overlong literal is caught by this guard itself.
func TestLongCNameEmission(test *testing.T) {
	test.Parallel()
	checked, loadError := load.Load([]string{"../../tests/oracle/testdata/long_field_name.a"})
	if loadError != nil {
		test.Fatal(loadError)
	}
	program, lowerError := lower.Lower(context.Background(), checked)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	source := C(program)
	if strings.Contains(source, "static const char message[] = ((const char[])") {
		test.Fatal("message array needs an initializer, not a compound expression")
	}
	for _, literal := range regexp.MustCompile(`"(?:\\.|[^"\\])*"`).FindAllString(source, -1) {
		if len(literal)-2 > longestLiteral {
			test.Fatalf("emitted a %d-byte C literal for a long name or message", len(literal)-2)
		}
	}
}
