package adapted_tree

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// 99-wasm-crypto-import moves sys.ts's crypto load from a guarded require inside getNodeSystem to a module-scope import
// of node:crypto, so the adapted compiler loads crypto when it loads and stops there on a Node without it (#a63qc3y).
// The adapter's test.cjs loads both compilers, stock TypeScript 6.0.3's, adamic/language/api's, and the adapted tree's
// built one, each in a Node of its own, with node:crypto present and made absent: present, both hash as Node's SHA-256;
// absent, stock falls back to djb2 and the adapted load stops. Mutant: the adapter's djb2-hash.patch, which stores
// generateDjb2Hash as createHash, red (adamic/language/adapt/99-wasm-crypto-import/test.mutants.md).
func TestWasmCryptoImportLoadsBothCompilers(test *testing.T) {
	test.Parallel()
	product := Product(test)
	repository := repositoryRoot(test)
	command := exec.Command(
		"node",
		filepath.Join(repository, "adamic/language/adapt/99-wasm-crypto-import/test.cjs"),
		filepath.Join(repository, "adamic/language/api/node_modules/typescript"),
		filepath.Join(product, "tree/built/local/typescript.js"),
	)
	output, runError := command.CombinedOutput()
	if runError != nil {
		test.Fatalf("test.cjs over stock and adapted TypeScript: %v\n%s", runError, output)
	}
	test.Logf("%s", output)
}
