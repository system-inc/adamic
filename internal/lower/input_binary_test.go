package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// readBinaryFile lowers to its own node, not readTextFile's, and the node's path is the string the program wrote.
func TestReadBinaryFileLowersToItsOwnNode(t *testing.T) {
	t.Parallel()
	program, err := lowerSource(t, "import { readBinaryFile } from 'adamic';\nconst result = readBinaryFile('data.bin');\nif (result.kind === 'Ok') {\n\tconsole.log(`${result.bytes.length}`);\n}\n")
	if err != nil {
		t.Fatal(err)
	}
	binary, text := 0, 0
	visit := func(node any) bool {
		switch read := node.(type) {
		case ir.ReadBinaryFile:
			binary++
			if read.Path.Type() != ir.String {
				t.Errorf("the path lowered as %v, want a string", read.Path.Type())
			}
		case ir.ReadTextFile:
			text++
		}
		return true
	}
	walk(program.Main, visit)
	for _, function := range program.Functions {
		walk(function.Body, visit)
	}
	if binary != 1 || text != 0 {
		t.Fatalf("got %d ReadBinaryFile and %d ReadTextFile, want 1 and 0", binary, text)
	}
}

// A path that isn't a string never reaches lowering: the checker refuses it, as it does readTextFile's.
func TestReadBinaryFileRefusesAPathThatIsNotAString(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"readTextFile", "readBinaryFile"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := load.Load([]string{writeAgreementSource(t, "main.a", "import { "+name+" } from 'adamic';\n"+name+"(1);\n")})
			var check *load.CheckError
			if !errors.As(err, &check) || !strings.Contains(err.Error(), "'number' is not assignable to parameter of type 'string'") {
				t.Fatalf("got %v, want the checker's refusal of a number for a string", err)
			}
		})
	}
}
