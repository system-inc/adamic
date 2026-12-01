package oracle

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/lower"
)

func TestKindUnionSources(t *testing.T) {
	t.Parallel()
	const directory = "internal/oracle/testdata/kind_union_sources"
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
	refusals := map[string]bool{"open-tag.ts": true, "write-tag.ts": true, "widened-slot.ts": true, "widened-slot-write.ts": true, "widened-nested.ts": true}
	stops := map[string]string{
		"call.ts":     "a write of field through a kind-checked cast's union, where D carries kind 4 but its layout holds no field",
		"same-tag.ts": "a write of field through a kind-checked cast's union, where OtherA carries kind 1 but its layout holds no field",
	}
	root, err := filepath.Abs(repository)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(root, directory))
	if err != nil {
		t.Fatal(err)
	}
	programs := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || filepath.Ext(name) != ".ts" {
			continue
		}
		programs++
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(root, directory, name)
			stem := strings.TrimSuffix(path, ".ts")
			program, err := lowered(t, path)
			switch {
			case outputs[name] != "":
				if err != nil {
					t.Fatal(err)
				}
				if got := readKindUnionOutcome(t, stem+".stop"); got != "lowers" {
					t.Fatalf("sidecar = %q, want lowers", got)
				}
				node := onNode(t, path)
				if node.exitCode != 0 || string(node.stdout) != outputs[name] || len(node.stderr) != 0 {
					t.Fatalf("Node: exit %d, stdout %q, stderr %q", node.exitCode, node.stdout, node.stderr)
				}
				for backend, result := range map[string]run{
					"native":     released(t, program),
					"JavaScript": onJavaScriptBackend(t, program),
				} {
					if result.exitCode != node.exitCode || !bytes.Equal(result.stdout, node.stdout) || !bytes.Equal(result.stderr, node.stderr) {
						t.Errorf("%s: exit %d, stdout %q, stderr %q", backend, result.exitCode, result.stdout, result.stderr)
					}
				}
			case stops[name] != "":
				var stop *lower.NotYet
				if !errors.As(err, &stop) {
					t.Fatalf("want NotYet, got %v", err)
				}
				where := strings.TrimPrefix(stop.Where, root+string(filepath.Separator))
				want := readKindUnionOutcome(t, stem+".stop")
				if got := "NotYet " + where; got != want || stop.What != stops[name] {
					t.Fatalf("got %q with %q, want %q with %q", got, stop.What, want, stops[name])
				}
			case refusals[name]:
				var refused *lower.Refused
				if !errors.As(err, &refused) {
					t.Fatalf("want a refusal, got %v", err)
				}
				got := strings.TrimPrefix(refused.Error(), root+string(filepath.Separator))
				if want := readKindUnionOutcome(t, stem+".refused"); got != want {
					t.Fatalf("got %q, want %q", got, want)
				}
			default:
				t.Fatalf("no outcome registered for %s", name)
			}
		})
	}
	if programs != 12 {
		t.Fatalf("got %d TypeScript programs, want 12", programs)
	}
}

func readKindUnionOutcome(t *testing.T, path string) string {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(contents))
}
