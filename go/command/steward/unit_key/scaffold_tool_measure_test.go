package unit_key

// Scaffold for #na6sav9, never landed: over every unit of the tree this checkout is, the tool sites the floor covers by
// name and what their arguments name. Run with SCAFFOLD_TOOL_MEASURE=1 go test -run TestScaffoldToolMeasure -v.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/unit_key/build_floor"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

func TestScaffoldToolMeasure(test *testing.T) {
	if os.Getenv("SCAFFOLD_TOOL_MEASURE") != "1" {
		test.Skip("the tool measure runs over the real tree only when SCAFFOLD_TOOL_MEASURE=1")
	}
	root, absoluteError := filepath.Abs("../../../..")
	if absoluteError != nil {
		test.Fatal(absoluteError)
	}
	executors, _ := os.ReadFile(filepath.Join(root, reads_lines.ExecutorsPath))
	compilerMap, _ := os.ReadFile(filepath.Join(root, compiler_census.MapPath))
	policy := Policy{
		BaseExecutors: executors, CandidateExecutors: executors,
		BaseCompilerMap: compilerMap, CandidateCompilerMap: compilerMap,
	}
	keyer, openError := Open(root, closure.RunCommand, policy)
	if openError != nil {
		test.Fatal(openError)
	}
	out, createError := os.Create(os.Getenv("SCAFFOLD_TOOL_MEASURE_OUT"))
	if createError != nil {
		test.Fatal(createError)
	}
	defer out.Close()
	type line struct {
		Unit   string                 `json:"unit"`
		Sites  []build_floor.ToolSite `json:"sites"`
		Unread int                    `json:"unreadToolSites"`
		Error  string                 `json:"error,omitempty"`
	}
	scaffoldUnitHook = func(floor *build_floor.Floor, unit build_floor.Unit) {
		sites, unread, sitesError := floor.ToolSites(unit)
		held := line{Unit: unit.Package, Sites: sites, Unread: unread}
		if sitesError != nil {
			held.Error = sitesError.Error()
		}
		encoded, _ := json.Marshal(held)
		out.Write(append(encoded, '\n'))
	}
	defer func() { scaffoldUnitHook = nil }()
	shared := Shared{Floor: FloorNone, Tools: map[string]string{"measure": "measure"}, GateInputs: "measure"}
	for _, importPath := range keyer.Packages() {
		if _, keyError := keyer.Key(shared, Unit{Package: importPath}); keyError != nil {
			test.Errorf("%s: %v", importPath, keyError)
		}
	}
}
