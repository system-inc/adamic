package oracle

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestOptionalCastFallthrough(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, stdout, panic, refusal string
	}{
		{name: "flags.ts", stdout: "true\nfalse\n"},
		{name: "kind.ts", stdout: "raw\nfallback\n"},
		{name: "package.ts", stdout: "true\nfalse\n"},
		{name: "wider.ts", stdout: "2\nundefined\n"},
		{
			name:    "no_view.ts",
			stdout:  "1\n",
			refusal: ":14:25: stage 0 can't lower a cast from Source to Target whose only failure is an optional field the source lacks, which no relation view checks: inner.y yet",
		},
		{
			name:    "write_hidden.ts",
			stdout:  "2\n",
			refusal: ":10:5: stage 0 can't lower a write to optional field y through a checked view, where a value reaching it is built as Base without y yet",
		},
		{name: "write_declared.ts", stdout: "2\n"},
		{
			name:   "lie.ts",
			stdout: "wrong\n",
			panic:  "adamic: panic: field read failed: (type as TypeParameter).isThisType matches no member of boolean | undefined; expected boolean | undefined, found string\n",
		},
		{
			name:    "flags.a",
			stdout:  "true\nfalse\n",
			refusal: ":11:29: Adamic 0.1 refuses an unproven relation from Type to TypeParameter: optional field constraint has no proven compatible presence/type; keep compatible optional fields in both views, or construct an object with explicitly compatible fields (adamic/no-optional-widening); use a proven upcast, narrow a discriminated union by its tag (`if (shape.kind !== 'Circle') panic('why')`), downcast along nominal class ancestry, or move the file to `.ts`, where a member cast is checked (adamic/no-unchecked-cast)",
		},
		{
			name:    "widening.ts",
			stdout:  "false\n",
			refusal: ":10:25: Adamic 0.1 refuses a value of type Type seen as TypeParameter, which can write string | number where number is read; make the wider type readonly (readonly T[], ReadonlyMap, readonly fields), which can't write; or copy the value ([...items], { ...item }) (adamic/invariant-mutable); use a proven upcast, cast a discriminated object union with unique literal or enum tags to members or a sub-union, or downcast along nominal class ancestry (adamic/no-unchecked-cast)",
		},
		{
			name:    "required.ts",
			stdout:  "false\n",
			refusal: ":11:25: stage 0 can't lower a checked view of TypeParameter over Type, which TypeParameter doesn't extend yet",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "internal/oracle/testdata/optional_cast_fallthrough", probe.name),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			node := run{stdout: []byte(probe.stdout)}
			if probe.stdout != "" {
				if difference := disagreement(node, onNode(test, path)); difference != "" {
					test.Fatal("source Node: " + difference)
				}
				test.Logf("Node: %q", node.stdout)
			}
			program, loweredError := lowered(test, path)
			if probe.refusal != "" {
				if loweredError == nil || strings.TrimPrefix(loweredError.Error(), path) != probe.refusal {
					test.Fatalf("refusal: %v", loweredError)
				}
				test.Log(loweredError)
				return
			}
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			want := node
			if probe.panic != "" {
				want = run{exitCode: 70, stderr: []byte(probe.panic)}
			}
			sanitized, binary := nativelyUncached(test, program)
			for backend, got := range map[string]run{
				"sanitized native": sanitized,
				"JavaScript":       onJavaScriptBackend(test, program),
			} {
				test.Logf("%s: exit %d, stdout %q, stderr %q", backend, got.exitCode, got.stdout, got.stderr)
				if difference := disagreement(want, got); difference != "" {
					test.Errorf("%s: %s", backend, difference)
				}
			}
			if want.exitCode == 0 {
				if report := leaksUncached(test, program, binary); report != "" {
					test.Fatal(report)
				}
			}
		})
	}
}
