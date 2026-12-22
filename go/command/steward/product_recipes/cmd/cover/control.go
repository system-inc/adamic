package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// A control is a product whose recipe is made to leave out a file it reads, so a run that doesn't name the file can't
// be believed of any other recipe.
type control struct {
	product string
	file    string
	tests   []string
}

// controlProgram is a program outside the corpus's list, so flow has one to lower. It is written for the controls' run
// and taken away after it.
const controlProgram = "go/tests/oracle/testdata/generators_several/cover_control.a"

const controlSource = `const words: string[] = ["cover", "control"];
for(const word of words) {
    console.log(word);
}
`

// controlPatches take the controls' files out of their recipes: flow's program, and both of record-union-slots', whose
// second is read after another product is built inside the build.
var controlPatches = []patch{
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

// controls are what a run must name before it is believed.
func controls() []control {
	var flow []string
	for shard := range 32 {
		flow = append(flow, fmt.Sprintf("go/internal/flow TestProduct_FlowCorpusRemainder_%03d", shard))
	}
	union := []string{"go/tests/oracle TestProduct_RecordUnionSlots"}
	return []control{
		{"flow corpus lowering ../../tests/oracle/testdata/generators_several/cover_control.a", controlProgram, flow},
		{"record-union-slots", "go/tests/oracle/testdata/records_union_null.a", union},
		{"record-union-slots", "go/tests/oracle/testdata/records_union_presence.a", union},
	}
}

// outcome is how a control came out of builds: Undeclared is the one that passes, and each other says what failed.
func (each control) outcome(builds []*build) string {
	said := "NotBuilt"
	for _, built := range builds {
		if built.Name != each.product {
			continue
		}
		switch {
		case built.undeclared[each.file] != "":
			return "Undeclared"
		case built.heard[each.file]:
			said = "Declared"
		case said == "NotBuilt":
			said = "NeverHeard"
		}
	}
	return said
}

// runControls runs the controls with overlay, which holds controlPatches, and says each one's outcome. An error is a
// control that came out any other way than undeclared, or a run that failed.
func runControls(
	runs *run,
	waits map[string][]string,
	say func(line string),
) (failed error) {
	program := filepath.Join(runs.root, filepath.FromSlash(controlProgram))
	// Made new, so a file of that name in the tree is never written over.
	file, createError := os.OpenFile(program, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if createError != nil {
		return createError
	}
	defer func() { failed = errors.Join(failed, os.Remove(program)) }()
	_, writeError := file.WriteString(controlSource)
	if joined := errors.Join(writeError, file.Close()); joined != nil {
		return joined
	}
	runs.tracked[controlProgram] = true
	defer delete(runs.tracked, controlProgram)
	var tests []string
	for _, each := range controls() {
		tests = append(tests, each.tests...)
	}
	slices.Sort(tests)
	builds, buildsError := runs.builds(slices.Compact(tests), waits)
	if buildsError != nil {
		return buildsError
	}
	for _, each := range controls() {
		said := each.outcome(builds)
		say(fmt.Sprintf("control: %s without %s in its recipe: %s", each.product, each.file, said))
		if said != "Undeclared" {
			failed = errors.Join(failed, fmt.Errorf("the control %s came out %s, want Undeclared, so this run can't "+
				"be believed of any recipe", each.product, said))
		}
	}
	return failed
}
