package lower

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

const kindWriteWhySource = `interface Base { readonly kind: string }
interface A extends Base { readonly kind: "a"; flowNode: number }
interface B extends Base { readonly kind: "b"; flowNode: number }
interface C extends Base { readonly kind: "c" }

function readKind(value: Base): string {
    return (value as A | B | C).kind;
}

function writeFlow(node: A | B): void {
    node.flowNode = 1;
}

const value: A = { kind: "a", flowNode: 0 };
console.log(readKind(value));
writeFlow(value);
`

func TestKindWriteWhyReportsParameterUnionFallback(t *testing.T) {
	// Each child gets a fresh process-wide setting and checker.
	if os.Getenv("ADAMIC_KIND_WRITE_WHY_TEST_CHILD") != "1" {
		t.Setenv("ADAMIC_KIND_WRITE_WHY_TEST_CHILD", "1")
		for _, setting := range []string{"", "1"} {
			t.Setenv("ADAMIC_KIND_WRITE_WHY", setting)
			if setting == "" {
				if err := os.Unsetenv("ADAMIC_KIND_WRITE_WHY"); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("ADAMIC_KIND_WRITE_WHY=%q: %v\n%s", setting, err, output)
			}
			t.Logf("ADAMIC_KIND_WRITE_WHY=%q\n%s", setting, output)
		}
		return
	}

	_, err := lowerSourceAs(t, kindWriteWhySource, ".ts")
	var stop *NotYet
	if !errors.As(err, &stop) {
		t.Fatalf("want NotYet, got %v", err)
	}
	t.Log(stop.What)
	const original = `a write of flowNode through a kind-checked cast's union, where C carries kind "c" but its layout holds no flowNode`
	if os.Getenv("ADAMIC_KIND_WRITE_WHY") == "" {
		if stop.What != original {
			t.Fatalf("want unchanged stop, got %q", stop.What)
		}
		return
	}
	const prefix = original + ` [why: receiver "node" has checker type A | B; kindUnionWriteLiterals used {"a", "b", "c"} (every proof literal, fallback: kindUnionReceiverTested: receiver has its declared union and kindUnionCastBinding found no kind-checked cast initializer); cast target A | B | C at `
	const suffix = `:7:13; carriers: C for "c" from kindTagCarriersOf index]`
	if !strings.HasPrefix(stop.What, prefix) || !strings.HasSuffix(stop.What, suffix) {
		t.Fatalf("want fallback with cast and carrier provenance, got %q", stop.What)
	}
}
