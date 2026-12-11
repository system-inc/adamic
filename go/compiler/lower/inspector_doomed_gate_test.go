package lower

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
)

func TestInspectorDoomedAbsentGateSkipsMemberLookups(test *testing.T) {
	test.Parallel()
	lowering, file := inspectorDoomedAnalysis(
		test,
		`const object={value:1}; function lookup(name:string):number{return 1;} lookup("inspector"); object.value;`,
	)
	member := inspectorDoomedNode(test, file, "value", false)
	if lowering.inspectorProgramHasRequire() || !lowering.inspectorRequireKnown {
		test.Fatal("an unrelated call with an inspector literal must not open the gate")
	}
	// The false fact is memoized. Neither entry may use the program or checker
	// again: a member lookup past the gate would dereference the nil checker.
	lowering.program, lowering.checker = nil, nil
	if root, require := lowering.inspectorRecordBuiltUse(member); root != nil || require != nil {
		test.Fatal("the absent gate reached the recorder")
	}
	if value, handled, inspectorDoomedValueError := lowering.inspectorDoomedValue(
		member,
	); value != nil || handled || inspectorDoomedValueError != nil {
		test.Fatalf("the absent gate reached the trap builder: %v %v %v", value, handled, inspectorDoomedValueError)
	}
	if len(lowering.inspectorSkippedContracts) != 0 {
		test.Fatal("the absent gate recorded a member")
	}
}

func TestInspectorDoomedGateSeesImportedModule(test *testing.T) {
	test.Parallel()
	dir := test.TempDir()
	entry := filepath.Join(dir, "main.ts")
	for name, source := range map[string]string{
		"main.ts":   `import { run } from './second.js'; run();`,
		"second.ts": `import 'node:process'; export function run():void { const inspector:typeof import('inspector')=require('inspector'); const session=new inspector.Session(); session.post('Profiler.enable'); }`,
	} {
		if writeError := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	program, loadError := load.Load([]string{entry})
	if loadError != nil {
		test.Fatal(loadError)
	}
	if len(program.Files()) != 1 {
		test.Fatal("the second module must not be a named root")
	}
	lowered, lowerError := Lower(test.Context(), program)
	if lowerError != nil {
		test.Fatalf("inspector require in a second module: %v", lowerError)
	}
	const message = `node:inspector.Session.post was reached through session, whose require("inspector") throws on every host Adamic targets`
	if !slices.Contains(lowered.Strings, message) {
		test.Fatal("the graph gate lost the imported module's doomed-use Panic")
	}
}
