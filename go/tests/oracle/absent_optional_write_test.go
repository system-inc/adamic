package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// A literal that leaves an optional field out has no slot for it, so a later write to that field is NotYet
// at compile time ("writing a possibly absent optional own field"), never the runtime's "a field the checker
// proved is there is missing". On main f245bfe4 the guard saw only a literal whose context was an interface:
// with type Branded = Mut & { brand: undefined }, v.name = "w" panicked natively where Node and the
// JavaScript backend print w (Language's m3 on #krv1hgh), and so did the write through const mv: Mut = v (m1).
// The guard matches the field by name, whatever spelled the type, so every road below stops at its write:
// an interface (m2, as before), an intersection, an upcast view of one, an alias of either, a generic
// constrained to the interface, and a compound and a logical assignment, and when two members both declare
// the field (Mut & { name?: string; ... }), an upcast and a generic write through Mut's. Matching by the
// field's declarations, as it did, missed a second interface that declares the field again: a literal
// typed Mut seen as Other, or put through a generic constrained to Other, panicked natively on main
// 72f23939 (#g2aj1pb's g3 and g6). A decoded object leaves out every optional field its text has no key
// for, so every optional field a decodeJson target reaches counts as left out (Memory's g1 and g2).
// The controls lower and agree with Node: a read of the absent field (m4), and a write to a field the
// program's only literal gave.
// Mutants: noteOmittedOptionalsOf skipping intersections again turns the intersection rows red (m3 panics
// natively); keying by the declaring node again turns the other_interface and other_generic rows red;
// dropping noteDecodedOptionals' call turns the decoded rows red.
func TestAbsentOptionalWriteIsNotYetWhateverSpellsTheType(test *testing.T) {
	test.Parallel()
	const mut = "interface Mut { name?: string; }\n"
	const branded = "type Branded = Mut & { brand: undefined };\n"
	for _, probe := range []struct{ name, source string }{
		{"interface", mut +
			"interface Branded extends Mut { brand: undefined; }\nconst v: Branded = { brand: undefined };\nv.name = 'w';\nconsole.log(String(v.name));\n"},
		{
			"intersection",
			mut + branded + "const v: Branded = { brand: undefined };\nv.name = 'w';\nconsole.log(String(v.name));\n",
		},
		{"intersection_upcast", mut +
			branded +
			"const v: Branded = { brand: undefined };\nconst mv: Mut = v;\nmv.name = 'w';\nconsole.log(String(mv.name));\n"},
		{
			"alias_of_interface",
			mut + "type Alias = Mut;\nconst v: Alias = {};\nv.name = 'w';\nconsole.log(String(v.name));\n",
		},
		{"alias_of_intersection", mut +
			branded +
			"type Again = Branded;\nconst v: Again = { brand: undefined };\nv.name = 'w';\nconsole.log(String(v.name));\n"},
		{"shared_upcast", mut +
			"type Both = Mut & { name?: string; brand: undefined };\nconst v: Both = { brand: undefined };\nconst mv: Mut = v;\nmv.name = 'w';\nconsole.log(String(mv.name));\n"},
		{"shared_generic", mut +
			"type Both = Mut & { name?: string; brand: undefined };\nfunction put<T extends Mut>(x: T): void {\n\tx.name = 'w';\n}\nconst v: Both = { brand: undefined };\nput(v);\nconsole.log(String(v.name));\n"},
		{"generic", mut +
			branded +
			"function put<T extends Mut>(x: T): void {\n\tx.name = 'w';\n}\nconst v: Branded = { brand: undefined };\nput(v);\nconsole.log(String(v.name));\n"},
		{
			"compound",
			mut + branded + "const v: Branded = { brand: undefined };\nv.name += 'w';\nconsole.log(String(v.name));\n",
		},
		{
			"logical",
			mut + branded + "const v: Branded = { brand: undefined };\nv.name ??= 'w';\nconsole.log(String(v.name));\n",
		},
		{"other_interface", mut +
			"interface Other { name?: string; }\nconst v: Mut = {};\nconst o: Other = v;\no.name = 'w';\nconsole.log(String(o.name));\n"},
		{"other_generic", mut +
			"interface Other { name?: string; }\nfunction put<T extends Other>(x: T): void {\n\tx.name = 'w';\n}\nconst v: Mut = {};\nput(v);\nconsole.log(String(v.name));\n"},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(probe.name+extension, func(test *testing.T) {
				test.Parallel()
				path := filepath.Join(test.TempDir(), probe.name+extension)
				if writeError := os.WriteFile(path, []byte(probe.source), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
				truth := onNode(test, path)
				if truth.exitCode != 0 || !strings.HasSuffix(string(truth.stdout), "w\n") {
					test.Fatalf(
						"source Node: exit %d, stdout %q, stderr %q",
						truth.exitCode,
						truth.stdout,
						truth.stderr,
					)
				}
				_, loweredError := lowered(test, path)
				var notYet *lower.NotYet
				if !errors.As(loweredError, &notYet) ||
					!strings.Contains(loweredError.Error(), "writing a possibly absent optional own field") {
					test.Fatalf("want the write NotYet as a possibly absent optional own field, got %v", loweredError)
				}
			})
		}
	}
	const decoded = "import { decodeJson } from 'adamic';\n" + mut
	for _, probe := range []struct{ name, source string }{
		{"decoded", decoded +
			"const r = decodeJson<Mut>('{}');\nif (r.outcome === 'Success') {\n\tconst v = r.value;\n\tv.name = 'w';\n\tconsole.log(String(v.name));\n}\n"},
		{"decoded_other", decoded +
			"interface Other { name?: string; }\nconst r = decodeJson<Mut>('{}');\nif (r.outcome === 'Success') {\n\tconst o: Other = r.value;\n\to.name = 'w';\n\tconsole.log(String(o.name));\n}\n"},
		{"decoded_nested", decoded +
			"interface Outer { inner: Mut[]; }\nconst r = decodeJson<Outer>('{\"inner\":[{}]}');\nif (r.outcome === 'Success') {\n\tconst v = r.value.inner[0];\n\tif (v !== undefined) {\n\t\tv.name = 'w';\n\t\tconsole.log(String(v.name));\n\t}\n}\n"},
	} {
		test.Run(probe.name+".a", func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), probe.name+".a")
			if writeError := os.WriteFile(path, []byte(probe.source), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			truth := onNode(test, path)
			if truth.exitCode != 0 || !strings.HasSuffix(string(truth.stdout), "w\n") {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			_, loweredError := lowered(test, path)
			var notYet *lower.NotYet
			if !errors.As(loweredError, &notYet) ||
				!strings.Contains(loweredError.Error(), "writing a possibly absent optional own field") {
				test.Fatalf("want the write NotYet as a possibly absent optional own field, got %v", loweredError)
			}
		})
	}
	for _, control := range []struct{ name, source, node string }{
		{
			"read_absent",
			mut + "const v: Mut & { brand: undefined } = { brand: undefined };\nconsole.log(String(v.name));\n",
			"undefined\n",
		},
		{
			"given",
			mut +
				branded +
				"const v: Branded = { brand: undefined, name: 'a' };\nv.name = 'w';\nconsole.log(String(v.name));\n",
			"w\n",
		},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(control.name+extension, func(test *testing.T) {
				test.Parallel()
				path := filepath.Join(test.TempDir(), control.name+extension)
				if writeError := os.WriteFile(path, []byte(control.source), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
				truth := onNode(test, path)
				if disagreement(run{stdout: []byte(control.node)}, truth) != "" {
					test.Fatalf(
						"source Node: exit %d, stdout %q, stderr %q",
						truth.exitCode,
						truth.stdout,
						truth.stderr,
					)
				}
				program, loweredError := lowered(test, path)
				if loweredError != nil {
					test.Fatalf("want it lowered, got %v", loweredError)
				}
				sanitized, _ := nativelyUncached(test, program)
				for backend, got := range map[string]run{
					"sanitized":  sanitized,
					"release":    releasedUncached(test, program),
					"javascript": onJavaScriptBackend(test, program),
				} {
					if difference := disagreement(truth, got); difference != "" {
						test.Errorf("%s: %s, stderr %q", backend, difference, got.stderr)
					}
				}
			})
		}
	}
}
