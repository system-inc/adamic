package estree

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
)

// Build-phase units use the same recipes and keys as standalone shards. The Go oracle's row is its owner's, in
// stage1/cohere/estree/oracles.
func TestProduct_ScalarEdgesLowered(test *testing.T) {
	test.Parallel()
	directory := scalarEdgeLowered(test, filepath.Join(root(test), "stage1/cohere/estree/main.ts"))
	build_cache.RequireArtifacts(
		test,
		directory,
		build_cache.Artifact{Name: "port.c"},
		build_cache.Artifact{Name: "port.mjs"},
	)
}

func TestProduct_ScalarEdgesSanitizedNative(test *testing.T) {
	test.Parallel()
	lowered := scalarEdgeLowered(test, filepath.Join(root(test), "stage1/cohere/estree/main.ts"))
	requireScalarEdgeBinary(test, scalarEdgeNative(test, lowered))
}

func requireScalarEdgeBinary(test *testing.T, binary string) {
	test.Helper()
	manifest := filepath.Join(test.TempDir(), "empty-manifest")
	if writeError := os.WriteFile(manifest, nil, 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	build_cache.RequireArtifacts(
		test,
		filepath.Dir(binary),
		build_cache.Artifact{
			Name:       filepath.Base(binary),
			Executable: true,
			Arguments:  []string{"--manifest", manifest},
		},
	)
}
