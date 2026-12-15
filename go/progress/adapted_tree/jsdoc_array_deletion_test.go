package adapted_tree

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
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
	// The probe's git reads the tree's checkpoint refs, and a tree in the runner's read-only shared cache is root's.
	// Its git configuration goes on the probe's command alone, so the test process's own environment, which everything
	// else it starts inherits, reads after the probe as it read before.
	gitRead := toolchain.GitReadEnvironment(tree)
	before := ownSettings(gitRead)
	command := exec.Command("node", probe, tree)
	command.Env = append(append(command.Environ(), "NODE_PATH="+modules), gitRead...)
	output, combinedOutputError := command.CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("JSDocArray deletion probe: %v\n%s", combinedOutputError, output)
	}
	if after := ownSettings(gitRead); after != before {
		test.Fatalf("the probe's git configuration reached the test process's environment: %s, was %s", after, before)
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

// ownSettings is how the test process's own environment sets each name environment sets, unset ones included.
func ownSettings(environment []string) string {
	var own []string
	for _, setting := range environment {
		name, _, _ := strings.Cut(setting, "=")
		value, set := os.LookupEnv(name)
		own = append(own, fmt.Sprintf("%s=%q (set %t)", name, value, set))
	}
	return strings.Join(own, ", ")
}
