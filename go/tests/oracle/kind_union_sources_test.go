package oracle

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

func TestKindUnionSources(test *testing.T) {
	test.Parallel()
	const directory = "go/tests/oracle/testdata/kind_union_sources"
	outputs := map[string]string{
		"mutable.ts":            "1\n7\n",
		"blast-radius-probe.ts": "other\n7\n",
		"erased-cast.ts":        "1\n7\n",
		"read-right.ts":         "1\n0\n0\n",
		"readonly-only.ts":      "3\n",
	}
	// A union source cast whose target member is wider at a writable slot is refused at the cast, as the same
	// cast from that member alone is: the tag test proves the member, never a slot's width (Lower's must), a slot
	// inside a field's type (widened-nested.ts) included. readonly-only.ts lowers at main too; mutable.ts is the
	// shape the readonly lift admits.
	refusals := map[string]bool{
		"open-tag.ts":           true,
		"write-tag.ts":          true,
		"widened-slot.ts":       true,
		"widened-slot-write.ts": true,
		"widened-nested.ts":     true,
	}
	stops := map[string]string{
		"call.ts":     "a write of field through a kind-checked cast's union, where D carries kind 4 but its layout holds no field",
		"same-tag.ts": "a write of field through a kind-checked cast's union, where OtherA carries kind 1 but its layout holds no field",
	}
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	entries, readDirectoryError := os.ReadDir(filepath.Join(root, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || filepath.Ext(name) != ".ts" {
			continue
		}
		programs++
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(root, directory, name)
			stem := strings.TrimSuffix(path, ".ts")
			program, loweredError := lowered(test, path)
			switch {
			case outputs[name] != "":
				if loweredError != nil {
					test.Fatal(loweredError)
				}
				if got := readKindUnionOutcome(test, stem+".stop"); got != "lowers" {
					test.Fatalf("sidecar = %q, want lowers", got)
				}
				node := onNode(test, path)
				if node.exitCode != 0 || string(node.stdout) != outputs[name] || len(node.stderr) != 0 {
					test.Fatalf("Node: exit %d, stdout %q, stderr %q", node.exitCode, node.stdout, node.stderr)
				}
				for backend, result := range map[string]run{
					"native":     released(test, program),
					"JavaScript": onJavaScriptBackend(test, program),
				} {
					if result.exitCode != node.exitCode ||
						!bytes.Equal(result.stdout, node.stdout) ||
						!bytes.Equal(result.stderr, node.stderr) {
						test.Errorf(
							"%s: exit %d, stdout %q, stderr %q",
							backend,
							result.exitCode,
							result.stdout,
							result.stderr,
						)
					}
				}
			case stops[name] != "":
				var stop *lower.NotYet
				if !errors.As(loweredError, &stop) {
					test.Fatalf("want NotYet, got %v", loweredError)
				}
				where := strings.TrimPrefix(stop.Where, root+string(filepath.Separator))
				want := readKindUnionOutcome(test, stem+".stop")
				if got := "NotYet " + where; got != want || stop.What != stops[name] {
					test.Fatalf("got %q with %q, want %q with %q", got, stop.What, want, stops[name])
				}
			case refusals[name]:
				var refused *lower.Refused
				if !errors.As(loweredError, &refused) {
					test.Fatalf("want a refusal, got %v", loweredError)
				}
				got := strings.TrimPrefix(refused.Error(), root+string(filepath.Separator))
				if want := readKindUnionOutcome(test, stem+".refused"); got != want {
					test.Fatalf("got %q, want %q", got, want)
				}
			default:
				test.Fatalf("no outcome registered for %s", name)
			}
		})
	}
	if programs != 12 {
		test.Fatalf("got %d TypeScript programs, want 12", programs)
	}
}

func readKindUnionOutcome(test *testing.T, path string) string {
	test.Helper()
	contents, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	return strings.TrimSpace(string(contents))
}
