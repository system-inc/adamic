package build_floor

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/internal/submodules"
)

// Every module go.work uses is the root's or one the root's go.mod replaces with its directory, so treeModules, which
// reads go.mod alone, names every module of the tree. One that go.work alone names would be taken for a module of go's
// cache, and an import of it that a unit's closure leaves out would be passed over in silence. Mutant: a module added
// to go.work alone.
func TestTheTreesModulesHoldEveryModuleTheWorkspaceUses(test *testing.T) {
	test.Parallel()
	root := filepath.Join("..", "..", "..", "..", "..")
	// Reads: go.mod
	modules, treeModulesError := New(Checkout{Root: root}, floorBaseline(test, `{}`)).treeModules()
	if treeModulesError != nil {
		test.Fatal(treeModulesError)
	}
	replacements, replacementsError := submodules.ReadGoModReplacements(filepath.Join(root, "go.mod"))
	if replacementsError != nil {
		test.Fatal(replacementsError)
	}
	directories := map[string]bool{".": true}
	for _, replacement := range replacements {
		if replacement.ReplacementVersion == "" && modules[replacement.ModulePath] {
			directories[path.Clean(replacement.ReplacementPath)] = true
		}
	}
	// Reads: go.work
	content, readError := os.ReadFile(filepath.Join(root, "go.work"))
	if readError != nil {
		test.Fatal(readError)
	}
	used := workspaceDirectories(string(content))
	if !slices.Contains(used, ".") {
		test.Fatalf("go.work uses %q, and the root isn't among them", used)
	}
	for _, directory := range used {
		if !directories[directory] {
			test.Errorf("go.work uses %s, and go.mod doesn't replace its module with ./%s: add the replace line, "+
				"since the floor learns the tree's modules from go.mod", directory, directory)
		}
	}
}

// workspaceDirectories are the directories a go.work's use lines name, one to a line or in a block.
func workspaceDirectories(content string) []string {
	var directories []string
	block := false
	for _, line := range strings.Split(content, "\n") {
		line, _, _ = strings.Cut(line, "//")
		fields := strings.Fields(strings.NewReplacer("(", " ( ", ")", " ) ").Replace(line))
		if len(fields) > 0 && fields[0] == "use" {
			fields = fields[1:]
			block = len(fields) > 0 && fields[0] == "("
			if !block && len(fields) > 0 {
				directories = append(directories, path.Clean(strings.Trim(fields[0], "\"`")))
			}
			continue
		}
		if len(fields) > 0 && fields[0] == ")" {
			block = false
		}
		if block && len(fields) > 0 {
			directories = append(directories, path.Clean(strings.Trim(fields[0], "\"`")))
		}
	}
	return directories
}
