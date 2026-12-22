package recipe_reads

import (
	_ "embed"
	"fmt"
)

// A Control is a product whose recipe is made to leave out what it reads, a file or another product, so a run that
// doesn't name it can't be believed of any other recipe. Held is one that holds the product it reads, and a run that
// names that can't be believed either.
type Control struct {
	Product string
	File    string
	Other   string
	Held    bool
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

// ControlTest builds two products that each read a third while they are built, through a function value, one holding it
// and one not. controlTestSource is its file, which only the controls' overlay holds.
const (
	ControlTest           = "go/internal/flow TestProduct_CoverControl"
	controlTestSourcePath = "go/internal/flow/cover_control_test.go"
)

// Controls are what a run must name before it is believed.
func Controls() []Control {
	var flow []string
	for shard := range 32 {
		flow = append(flow, fmt.Sprintf("go/internal/flow TestProduct_FlowCorpusRemainder_%03d", shard))
	}
	union := []string{"go/tests/oracle TestProduct_RecordUnionSlots"}
	return []Control{
		{Product: controlProduct, File: ControlProgram, Tests: flow},
		{Product: "record-union-slots", File: "go/tests/oracle/testdata/records_union_null.a", Tests: union},
		{Product: "record-union-slots", File: "go/tests/oracle/testdata/records_union_presence.a", Tests: union},
		{Product: "cover control forgetting", Other: "cover control read", Tests: []string{ControlTest}},
		{Product: "cover control holding", Other: "cover control read", Held: true, Tests: []string{ControlTest}},
	}
}

//go:embed control_test.go.txt
var controlTestSource string

// ControlFiles are the files only the controls' overlay holds, by their paths from the root.
var ControlFiles = map[string]string{controlTestSourcePath: controlTestSource}

// Want is the Outcome that passes.
func (each Control) Want() string {
	switch {
	case each.Held:
		return "Held"
	case each.Other != "":
		return "Unheld"
	}
	return "Undeclared"
}

// Outcome is how a control came out of builds: Want is the one that passes, and each other says what failed.
func (each Control) Outcome(builds []*Build) string {
	said := "NotBuilt"
	byKey := map[string]*Build{}
	for _, built := range builds {
		byKey[built.Key] = built
	}
	for _, built := range builds {
		if built.Name != each.Product {
			continue
		}
		if each.Other != "" {
			said = "NeverHeard"
			for key := range built.products {
				if other := byKey[key]; other != nil && other.Name == each.Other {
					if built.lacks(other) != "" {
						return "Unheld"
					}
					said = "Held"
				}
			}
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
