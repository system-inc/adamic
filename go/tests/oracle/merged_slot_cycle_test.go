package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

// A merged member's slot is reserved Absent, and a class whose layout holds an Absent slot is built down
// emit_objects.go's constructionFields, whose object is never adopted into a graph region. So a merged slot
// that could point onward could close a cycle nothing frees (Language's c01 on #86cmqrp, counted: one
// allocation, no frees, and LeakSanitizer clean). A merged member that can hold a reference gets no slot and
// stops at compile time (mergedLeaf); a string member keeps its slot (TestMergedMemberSlot). Its controls: the
// same cycle through a field the class declares is in a graph region and frees whole, counted.
func TestMergedSlotCycleStops(test *testing.T) {
	test.Parallel()
	const stop = "accessing other from the interface merge of class M, whose slot could hold a reference to another object, and a merged slot can't hold one yet, since a cycle through it would never be freed; declare other on class M itself"
	for _, testCase := range []struct{ name, source string }{
		// c01: the cycle through the merged slot.
		{
			"cycle",
			"class M { a = 1 }\ninterface M { other?: M }\nconst m = new M();\nm.other = m;\nconsole.log(String(m.other === m));\n",
		},
		// c00: the same write to a second instance. The rule is the slot's, not the program's, so it stops too.
		{
			"second instance",
			"class M { a = 1 }\ninterface M { other?: M }\nconst m = new M();\nconst n = new M();\nm.other = n;\nconsole.log(String(m.other === n));\n",
		},
		// A read alone of the merged reference member stops the same way.
		{
			"read",
			"class M { a = 1 }\ninterface M { other?: M }\nconst m = new M();\nconsole.log(String(m.other === undefined));\n",
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), "main.ts")
			if writeError := os.WriteFile(path, []byte(testCase.source), 0o600); writeError != nil {
				test.Fatal(writeError)
			}
			_, loweredError := lowered(test, path)
			var notYet *lower.NotYet
			if !errors.As(loweredError, &notYet) || !strings.Contains(notYet.What, stop) {
				test.Fatalf("got %v, want NotYet %q", loweredError, stop)
			}
		})
	}
}

// c02: the declared-field twin of the cycle. It agrees with Node and frees whole on the counted build.
func TestMergedSlotCycleDeclaredFieldFrees(test *testing.T) {
	test.Parallel()
	const source = "class M { a = 1; other: M | undefined = undefined }\nconst m = new M();\nm.other = m;\nconsole.log(String(m.other === m));\n"
	path := filepath.Join(test.TempDir(), "main.ts")
	if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	truth := onNode(test, path)
	got, _ := natively(test, program)
	if difference := disagreement(truth, got); difference != "" {
		test.Fatalf("native: %s; Node %q; native %q; stderr %q", difference, truth.stdout, got.stdout, got.stderr)
	}
	counted := filepath.Join(test.TempDir(), "counted")
	if buildError := native.Build(native.C(program), counted, native_runtime.Options{Count: true}); buildError != nil {
		test.Fatal(buildError)
	}
	ran := execute(test, counted)
	if report := leak_check.Unbalanced(
		leak_check.Run{Stdout: ran.stdout, Stderr: ran.stderr, ExitCode: ran.exitCode},
	); report != "" {
		test.Fatal(report)
	}
}
