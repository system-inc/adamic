package lower

import (
	"context"
	"errors"
	"github.com/system-inc/adamic/go/compiler/load"
	"os"
	"path/filepath"
	"testing"
)

func programCycleRefusalParity(test *testing.T, source string) {
	test.Helper()
	path := filepath.Join(test.TempDir(), "main.a")
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	var baseline *Refused
	for _, enabled := range []bool{false, true} {
		loaded, loadError := load.Load([]string{path})
		if loadError != nil {
			test.Fatal(loadError)
		}
		_, lowerWithOptionsError := LowerWithOptions(context.Background(), loaded, Options{ProgramRegion: enabled})
		var refused *Refused
		if !errors.As(lowerWithOptionsError, &refused) {
			test.Fatalf("ProgramRegion=%t: got %v, want Refused", enabled, lowerWithOptionsError)
		}
		if !enabled {
			baseline = refused
		} else if refused.What != baseline.What || refused.Fix != baseline.Fix {
			test.Fatalf("Program changed refusal: got %#v, want %#v", refused, baseline)
		}
	}
}

// A record cycle lowers in both modes since records joined graph regions (#1vb0x5s): a graph record is
// never a Program member (ir.RecordLiteral has no ProgramRegion stamp), so the Program region changes
// nothing about it. Oracle's TestGraphRecordOnACycle holds both programs to Node and the counted build.
func TestProgramRecordCycleLowersInBothModes(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		`interface R {[key:string]:R} const r:R={}; r['self']=r;`,
		`interface Node {links:Record<string,Node>} const a:Node={links:{}}; a.links['self']=a;`,
	} {
		path := filepath.Join(test.TempDir(), "main.a")
		if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		for _, enabled := range []bool{false, true} {
			loaded, loadError := load.Load([]string{path})
			if loadError != nil {
				test.Fatal(loadError)
			}
			if _, lowerWithOptionsError := LowerWithOptions(
				context.Background(),
				loaded,
				Options{ProgramRegion: enabled},
			); lowerWithOptionsError != nil {
				test.Fatalf("ProgramRegion=%t: %v", enabled, lowerWithOptionsError)
			}
		}
	}
}

func TestProgramPromiseCycleRefusalMatchesDefault(test *testing.T) {
	test.Parallel()
	programCycleRefusalParity(test, `interface Box { promise: Promise<Box> | undefined; }
function stash(box: Box, promise: Promise<Box>): void { box.promise = promise; }
const box: Box = {promise: undefined};
const promise = Promise.resolve(box);
stash(box,promise);`)
}
