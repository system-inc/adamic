package oracle

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

func init() {
	for _, name := range []string{
		"native-enum-map",
		"native-call-before-enum",
		"safe-helper",
		"safe-constructor",
		"callable-selection",
		"call-graph-24",
		"unknown-after",
		"computed-key-after",
		"computed-key-const",
		"unknown-computed-key",
	} {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{"go/tests/typescript/fixtures/enum-init-reach/" + name + ".a", true, false})
	}
}

func TestEnumInitializationNode(test *testing.T) {
	test.Parallel()
	for _, name := range []string{
		"native-enum-map",
		"native-call-before-enum",
		"safe-helper",
		"safe-constructor",
		"callable-selection",
		"call-graph-24",
		"unknown-after",
		"computed-key-after",
		"computed-key-const",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/typescript/fixtures/enum-init-reach", name+".a"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			truth := onNode(test, path)
			if truth.exitCode != 0 {
				test.Fatalf("Node: %+v", truth)
			}
			sanitized, binary := nativelyUncached(test, program)
			for _, got := range []run{sanitized, releasedUncached(test, program), onJavaScriptBackend(test, program)} {
				if difference := disagreement(truth, got); difference != "" {
					test.Fatalf("%s: %+v", difference, got)
				}
			}
			if report := leaks(test, program, binary); report != "" {
				test.Fatal(report)
			}
		})
	}
	for _, name := range []string{
		"reaching-direct",
		"reaching-helper",
		"reaching-cycle",
		"reaching-constructor",
		"reaching-derived",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/typescript/fixtures/enum-init-reach", name+".a"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if truth.exitCode == 0 || !strings.Contains(string(truth.stderr), "TypeError") {
				test.Fatalf("Node must fail at pending enum: %+v", truth)
			}
			_, loweredError := lowered(test, path)
			var gap *lower.NotYet
			if !errors.As(loweredError, &gap) ||
				gap.What != "reading an enum before its runtime initialization; move the call after "+
					"the enum declaration" ||
				!strings.Contains(gap.Where, ":2:") {
				test.Fatalf("lost reaching-call refusal: %v", loweredError)
			}
		})
	}
}

// Ruling: Adamic.md#enums.read-before-initialization.
func TestEnumInitializationUnknownPinned(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"unknown-before", "unknown-callback", "unknown-property"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/typescript/fixtures/enum-init-reach", name+".a"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if truth.exitCode == 0 ||
				string(truth.stdout) != "before\n" ||
				!strings.Contains(string(truth.stderr), "TypeError") {
				test.Fatalf("source Node: %+v", truth)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			want := run{
				stdout:   []byte("before\n"),
				stderr:   []byte("adamic: panic: ReferenceError: Cannot access 'Pending' before initialization\n"),
				exitCode: 70,
			}
			sanitized, _ := nativelyUncached(test, program)
			for _, got := range []run{sanitized, releasedUncached(test, program), onJavaScriptBackend(test, program)} {
				if difference := disagreement(want, got); difference != "" {
					test.Fatalf("%s: %+v", difference, got)
				}
			}
		})
	}
}

// A computed key naming an ordinary enum member, met before the enum is initialized, has two meanings by who strips
// its types: Node's transform-mode stripper, the oracle's Node, inlines Pending.Low and prints initializer and 1,
// where tsc's emit keeps the run-time read and throws TypeError. Adamic stops at the unproven read under both, exit
// 70 with the row's ReferenceError (Adamic's ruling on #kgngvxj), and backend_divergences.json holds the row the
// fixture runner and the admission delta read. Mutant: numericKeyRead returning nil, so (A) names the field without
// reading the member, prints initializer and 1 again, red here.
// Ruling: Adamic.md#enums.const-member-computed-key.
func TestEnumInitializationComputedKeyStops(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/typescript/fixtures/enum-init-reach/unknown-computed-key.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	stripped := run{stdout: []byte("before\ninitializer\n1\n"), exitCode: 0}
	if difference := disagreement(stripped, onNode(test, path)); difference != "" {
		test.Fatalf("the oracle's Node, which inlines the member: %s", difference)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	want := run{
		stdout:   []byte("before\n"),
		stderr:   []byte("adamic: panic: ReferenceError: Cannot access 'Pending' before initialization\n"),
		exitCode: 70,
	}
	sanitized, _ := nativelyUncached(test, program)
	for _, got := range []run{sanitized, releasedUncached(test, program), onJavaScriptBackend(test, program)} {
		if difference := disagreement(want, got); difference != "" {
			test.Fatalf("%s: %+v", difference, got)
		}
	}
}
