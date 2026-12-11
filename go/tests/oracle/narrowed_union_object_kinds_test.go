package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// typeof says object for a typed array and a class instance alike, so a local narrowed to Box by instanceof can't be
// checked once a call has written a typed array into it. localRead used to stop only when the union also held an
// object, array, Map or record held unlike the narrowed member, and let every other object kind through to be read as
// a Box: on main, release native printed 0 for this fixture where Node prints undefined. It now lets through, beside
// the narrowed members, only undefined, null (which the recheck then tests for) and the kinds typeof tells from an
// object (number, boolean, string, function, their maybe pairs), so every other member stops at the narrowing, a kind
// added to the IR later too. An Array.isArray recheck keeps its own list. The fixtures sit in reland_refused, beside
// narrowed_union_record_tag.ts, since they don't lower and the flow and fresh corpora lower every program in testdata.
// Mutant: the old list put back in go/compiler/lower/lowering_locals.go; with it applied, this test goes red, and
// ADAMIC_NARROWED_OBJECT_KINDS_MUTANT=1 holds the mutant's admitted program to Node on sanitized and release native to
// show the miscompile (testdata/narrowed-union-object-kinds-mutant.json).
func TestNarrowedUnionTypedArrayTag(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/reland_refused/narrowed_union_typed_array_tag.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	if disagreement(run{stdout: []byte("undefined\n")}, truth) != "" {
		test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
	}
	program, loweredError := lowered(test, path)
	if os.Getenv("ADAMIC_NARROWED_OBJECT_KINDS_MUTANT") == "1" {
		if loweredError != nil {
			test.Fatalf("the mutant must admit the program: %v", loweredError)
		}
		native, _ := nativelyUncached(test, program)
		for name, got := range map[string]run{"native": native, "release": releasedUncached(test, program)} {
			if disagreement(truth, got) == "" {
				test.Fatalf("the mutant's %s program agrees with Node: %+v", name, got)
			}
			test.Logf(
				"mutant admits it: %s exit %d, stdout %q, stderr %q where Node prints %q",
				name,
				got.exitCode,
				got.stdout,
				got.stderr,
				truth.stdout,
			)
		}
		return
	}
	refusedAtNarrowing(test, loweredError, "narrowed_union_typed_array_tag.ts:8:4")
}

// A promise and another class are each typeof object too, so each stops at the narrowing. On main, release native
// printed 0 for the promise and 5.15e-310 for the other class, where Node prints undefined.
func TestNarrowedUnionObjectKindTags(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ file, at string }{
		{"narrowed_union_promise_tag.ts", "8:4"},
		{"narrowed_union_class_tag.ts", "12:4"},
	} {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/reland_refused", probe.file),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			if truth := onNode(test, path); disagreement(run{stdout: []byte("undefined\n")}, truth) != "" {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			_, loweredError := lowered(test, path)
			refusedAtNarrowing(test, loweredError, probe.file+":"+probe.at)
		})
	}
}

// null is typeof object as well, but it needn't stop the read: where the union holds it, the recheck tests for it.
// Box | number | null, nulled by a call inside the narrowed block, now panics as the narrowing's other members do
// (TestNarrowedUnionMemberCheck), where main's release native read 4.8e-310 and sanitized saw a global overflow at
// adamic_null; Node throws a TypeError. Box | null is held as one object reference, not a union, so it never reaches
// this recheck: defined (go/compiler/lower/lowering_narrowed.go) checks the reference the checker narrowed null out of
// and throws Node's own TypeError, on every backend, on main and here.
func TestNarrowedNullableObjectRead(test *testing.T) {
	test.Parallel()
	typeError := run{
		exitCode: 70,
		stderr:   []byte("adamic: panic: TypeError: Cannot read properties of null (reading 'v')\n"),
	}
	for _, probe := range []struct {
		name, union string
		want        run
	}{
		{"object", "Box | null", typeError},
		{"union", "Box | number | null", run{exitCode: 70, stderr: []byte(
			"adamic: panic: union member where the checker narrowed it away: a call since the narrowing put it back\n",
		)}},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), "narrowed_nullable_"+probe.name+".ts")
			source := "class Box { v = 1; }\nlet x: " +
				probe.union +
				" = new Box();\nfunction clear(): void { x = null; }\nif (x instanceof Box) {\n    clear();\n    console.log(String(x.v));\n}\n"
			if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			if truth := onNode(test, path); disagreement(typeError, truth) != "" {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			native, _ := nativelyUncached(test, program)
			for name, got := range map[string]run{
				"native":     native,
				"release":    releasedUncached(test, program),
				"JavaScript": onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(probe.want, got); difference != "" {
					test.Fatalf(
						"%s: %s: exit %d, stdout %q, stderr %q",
						name,
						difference,
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
		})
	}
}

func refusedAtNarrowing(test *testing.T, loweredError error, where string) {
	test.Helper()
	var notYet *lower.NotYet
	if !errors.As(loweredError, &notYet) || !strings.Contains(loweredError.Error(), where) || !strings.Contains(
		loweredError.Error(),
		"stage 0 can't lower a narrowed union member whose object tag cannot be checked with typeof; keep differently held object kinds in separately typed variables yet",
	) {
		test.Fatalf("want the object-tag NotYet at the narrowing, got %v", loweredError)
	}
}
