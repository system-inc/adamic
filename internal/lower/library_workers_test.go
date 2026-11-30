package lower

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/load"
)

// kvInterface is the Workers KV binding's members as the prelude declares them, so a lookalike differs from the real
// one only in the module that declares it.
const kvInterface = "export interface KvNamespace {\n\tget(key: string): Promise<string | null>;\n\tput(key: string, value: string): Promise<void>;\n\tdelete(key: string): Promise<void>;\n}\n"

// TestKvMemberIsRecognizedOnlyFromTheWorkersHome holds lowering's recognition of a KV member to the module load names
// (load.WorkersModule): a call through KvNamespace imported from the Workers home lowers as the Worker capability's
// member, and the same call through a program's own module named Kv, declaring the same members, is no capability.
func TestKvMemberIsRecognizedOnlyFromTheWorkersHome(t *testing.T) {
	t.Parallel()
	const call = "export function read(kv: KvNamespace): Promise<string | null> {\n\treturn kv.get('key');\n}\n"
	for _, probe := range []struct {
		name  string
		files [][2]string
		want  string
	}{
		{"the Workers home", [][2]string{{"main.a", "import type { KvNamespace } from '" + load.WorkersModule + "';\n" + call}}, "workers:KvNamespace.get"},
		{"a lookalike module named Kv", [][2]string{{"main.a", "import type { KvNamespace } from './Kv.a';\n" + call}, {"Kv.a", kvInterface}}, ""},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			directory := t.TempDir()
			for _, file := range probe.files {
				if err := os.WriteFile(filepath.Join(directory, file[0]), []byte(file[1]), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			program, err := load.Load([]string{filepath.Join(directory, "main.a")})
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			entry := program.Files()[0]
			types, release := program.Checker(context.Background(), entry)
			defer release()
			var member *ast.Node
			var visit ast.Visitor
			visit = func(node *ast.Node) bool {
				if node.Kind == ast.KindPropertyAccessExpression && node.Name().Text() == "get" {
					member = node.Name()
					return true
				}
				return node.ForEachChild(visit)
			}
			entry.AsNode().ForEachChild(visit)
			if member == nil {
				t.Fatal("the program's kv.get is missing")
			}
			if got := workersMemberName(types.GetSymbolAtLocation(member)); got != probe.want {
				t.Errorf("workersMemberName(kv.get) = %q, want %q", got, probe.want)
			}
		})
	}
}
