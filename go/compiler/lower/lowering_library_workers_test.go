package lower

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/load"
)

// kvNamespaceLookalike declares the Workers KV binding's members as the prelude does, so a program's own
// module named Kv differs from the real one only in being its own.
const kvNamespaceLookalike = `export interface KvNamespace {
	get: (key: string) => Promise<string | null>;
	put: (key: string, value: string) => Promise<void>;
	delete: (key: string) => Promise<void>;
}
`

// Lowering recognizes a KV member by the module load names, load.WorkersModule. A call through
// KvNamespace imported from the Workers home is the Worker capability's member, and the same call through
// a lookalike module of the program's is no capability.
func TestKvMemberIsRecognizedOnlyFromTheWorkersHome(test *testing.T) {
	test.Parallel()
	const call = "export function read(kv: KvNamespace): Promise<string | null> {\n\treturn kv.get('key');\n}\n"
	for _, probe := range []struct {
		name  string
		files [][2]string
		want  string
	}{
		{
			name: "the Workers home",
			files: [][2]string{
				{"main.a", "import type { KvNamespace } from '" + load.WorkersModule + "';\n" + call},
			},
			want: "workers:KvNamespace.get",
		},
		{
			name: "a lookalike module named Kv",
			files: [][2]string{
				{"main.a", "import type { KvNamespace } from './Kv.a';\n" + call},
				{"Kv.a", kvNamespaceLookalike},
			},
			want: "",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			directory := test.TempDir()
			for _, file := range probe.files {
				path := filepath.Join(directory, file[0])
				if writeError := os.WriteFile(path, []byte(file[1]), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
			}
			program, loadError := load.Load([]string{filepath.Join(directory, "main.a")})
			if loadError != nil {
				test.Fatalf("Load: %v", loadError)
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
				test.Fatal("the program's kv.get is missing")
			}
			if got := workersMemberName(types.GetSymbolAtLocation(member)); got != probe.want {
				test.Errorf("workersMemberName(kv.get) = %q, want %q", got, probe.want)
			}
		})
	}
}
