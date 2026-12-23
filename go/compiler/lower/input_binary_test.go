package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// readBinaryFile lowers to its own node, not readTextFile's, and the node's path is the string the program wrote.
func TestReadBinaryFileLowersToItsOwnNode(test *testing.T) {
	test.Parallel()
	program, lowerSourceError := lowerSource(
		test,
		"import { readBinaryFile } from 'adamic';\nconst result = readBinaryFile('data.bin');\n"+
			"if (result.outcome === 'Success') {\n\tconsole.log(`${result.bytes.length}`);\n}\n",
	)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	binary, text := 0, 0
	visit := func(node any) bool {
		switch read := node.(type) {
		case ir.ReadBinaryFile:
			binary++
			if read.Path.Type() != ir.String {
				test.Errorf("the path lowered as %v, want a string", read.Path.Type())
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
		test.Fatalf("got %d ReadBinaryFile and %d ReadTextFile, want 1 and 0", binary, text)
	}
}

// A path that isn't a string never reaches lowering: the checker refuses it, as it does File.readText's.
func TestReadBinaryFileRefusesAPathThatIsNotAString(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"readText", "readBytes"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			_, loadError := load.Load(
				[]string{writeAgreementSource(
					test,
					"main.a",
					"import { File } from 'adamic:file-system/File';\nFile."+name+"(1);\n",
				)},
			)
			var check *load.CheckError
			if !errors.As(loadError, &check) ||
				!strings.Contains(loadError.Error(), "'number' is not assignable to parameter of type 'string'") {
				test.Fatalf("got %v, want the checker's refusal of a number for a string", loadError)
			}
		})
	}
}
