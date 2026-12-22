package recipe_reads

import "fmt"

// A Control is a product whose recipe is made to leave out a file it reads, so a run that doesn't name the file can't
// be believed of any other recipe.
type Control struct {
	Product string
	File    string
	Tests   []string
}

// ControlProgram is a program outside the corpus's list, so flow has one to lower. It is written for a run and taken
// away after it.
const ControlProgram = "go/tests/oracle/testdata/generators_several/cover_control.a"

// controlProduct is what flow names its lowering of ControlProgram.
const controlProduct = "flow corpus lowering ../../tests/oracle/testdata/generators_several/cover_control.a"

// ControlSource is ControlProgram's text.
const ControlSource = `const words: string[] = ["cover", "control"];
for(const word of words) {
    console.log(word);
}
`

// ControlPatches take the controls' files out of their recipes: flow's program, and both of record-union-slots', whose
// second is read after another product is built inside the build.
var ControlPatches = []Patch{
	{"go/internal/flow/corpus_products_test.go", false, [][2]string{{
		"\"dedication\"), program...),\n", "\"dedication\"), program[:0]...),\n",
	}}},
	{"go/tests/oracle/record_union_slots_test.go", false, [][2]string{{
		`			"go/tests/oracle/record_union_slots_test.go",
			"go/tests/oracle/testdata/records_union_null.a",
			"go/tests/oracle/testdata/records_union_presence.a",
		}),
`, `			"go/tests/oracle/record_union_slots_test.go",
		}),
`,
	}}},
}

// Controls are what a run must name before it is believed.
func Controls() []Control {
	var flow []string
	for shard := range 32 {
		flow = append(flow, fmt.Sprintf("go/internal/flow TestProduct_FlowCorpusRemainder_%03d", shard))
	}
	union := []string{"go/tests/oracle TestProduct_RecordUnionSlots"}
	return []Control{
		{controlProduct, ControlProgram, flow},
		{"record-union-slots", "go/tests/oracle/testdata/records_union_null.a", union},
		{"record-union-slots", "go/tests/oracle/testdata/records_union_presence.a", union},
	}
}

// Outcome is how a control came out of builds: Undeclared is the one that passes, and each other says what failed.
func (each Control) Outcome(builds []*Build) string {
	said := "NotBuilt"
	for _, built := range builds {
		if built.Name != each.Product {
			continue
		}
		switch {
		case built.undeclared[each.File] != "":
			return "Undeclared"
		case built.heard[each.File]:
			said = "Declared"
		case said == "NotBuilt":
			said = "NeverHeard"
		}
	}
	return said
}
