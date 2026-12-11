package adapted_tree

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// The JSDocArray deletion must preserve LocalsContainer when TypeScript strips
// internal declarations (#7ez1s16). The adapter probe replays the product's
// checkpoints and requires an orphaned @internal comment to be refused before
// any writes. Accepting the orphaned span makes the probe fail.
func TestJsDocArrayDeletionKeepsLocalsContainer(test *testing.T) {
	test.Parallel()
	root := repositoryRoot(test)
	modules := filepath.Join(root, "adamic/language/api/node_modules")
	tree := filepath.Join(Product(test), "tree")
	probe := filepath.Join(root, "adamic/language/adapt/99-correctness-tags-cache-table/deletion-test.cjs")
	command := exec.Command("node", probe, tree)
	command.Env = append(command.Environ(), "NODE_PATH="+modules)
	output, combinedOutputError := command.CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("JSDocArray deletion probe: %v\n%s", combinedOutputError, output)
	}

	const want = `Clean after-checkpoint: five unchanged files; declaration stripping keeps LocalsContainer.
Before-checkpoint application reproduces all five after-checkpoint files.
Orphaned comment hides LocalsContainer and the adapter refuses before writing.
`
	if string(output) != want {
		test.Fatalf("JSDocArray deletion probe output:\n%s\nwant:\n%s", output, want)
	}
	test.Logf("\n%s", output)
}
