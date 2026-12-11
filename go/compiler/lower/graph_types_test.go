package lower

import (
	"context"
	"errors"
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGraphLiteralMethodAllocation(test *testing.T) {
	test.Parallel()
	program, lowerSourceError := lowerSource(
		test,
		`function make():void {let holder:{read():number}|undefined;const value={read():number{return holder===undefined?0:1;}};holder=value;console.log('made');}make();`,
	)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	test.Logf("graph types %v", program.GraphTypes)
	found := false
	for _, function := range program.Functions {
		walk(function.Body, func(node any) bool {
			if literal, ok := node.(ir.ObjectLiteral); ok {
				found = true
				if !program.IsGraph(literal.GraphTypes) {
					test.Errorf("cyclic method holder allocation is counted: types %v", literal.GraphTypes)
				}
			}
			return true
		})
	}
	if !found {
		test.Fatal("missing method holder allocation")
	}
}

// Ruling: Adamic.md#memory.no-cycle-collector.
func TestGraphSeedsOnlyTypedCycleRefusals(test *testing.T) {
	test.Parallel()
	other := errors.New("slot classification failed")
	var absent *Refused
	for _, givenError := range []error{
		nil,
		absent,
		other,
		fmt.Errorf("wrapped: %w", other),
		&NotYet{What: "unknown slot"},
		&Refused{What: "not a cycle"},
		&Refused{What: "a cycle reference counting can't free"},
	} {
		seed, got := graphSeed(givenError)
		if seed || got != givenError {
			test.Errorf("graphSeed(%v) = (%t, %v), want unchanged non-seed", givenError, seed, got)
		}
	}
	refusal := &Refused{cycle: true, What: "slot cycle"}
	for _, givenError := range []error{refusal, fmt.Errorf("wrapped: %w", refusal)} {
		if seed, got := graphSeed(givenError); !seed || got != nil {
			test.Errorf("cycle proof was not a seed: %t, %v", seed, got)
		}
	}
}

func TestGraphAdoptionBoundaryNamesOffendingNode(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, marker, what string }{
		{"dynamic literal", `const source: {visible:number;[key:string]:number|string} = {visible:1};
source['late']=2;
console.log(Object.keys(source).join(','));`, "{visible:1}", "a dynamic-shape object in a graph program"},
		{"dynamic property", `function code(value:unknown):string|undefined {
 return typeof value==='object' && value!==null && 'code' in value && typeof value.code==='string' ? value.code : undefined;
}
console.log(String(code({code:'ok'})));`, "value.code", "a dynamic-shape object in a graph program"},
		{"aliased enumeration", `const enumerate=Object.entries;
interface Visible {readonly visible:number}
function show(view:Visible):void {
 const entries:[string,number][]=enumerate(view);
 console.log(String(entries.length));
}
show({visible:1});`, "enumerate(view)", "a dynamic-shape object in a graph program"},
		{"checked enumeration", `interface Visible {readonly visible:number}
function show(view:Visible):void {
 const entries:[string,number][]=Object.entries(view);
 console.log(String(entries.length));
}
show({visible:1});`, "Object.entries(view)", "a dynamic-shape object in a graph program"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			// Checked views left this table with slice 3 (#ef727kr): a graph program holds them now.
			extension := ".a"
			directory := test.TempDir()
			main := filepath.Join(directory, "main"+extension)
			cause := filepath.Join(directory, "cause"+extension)
			source := "// The offending node is in an imported module.\n\n" + probe.source + "\nexport {};\n"
			if writeError := os.WriteFile(cause, []byte(source), 0o600); writeError != nil {
				test.Fatal(writeError)
			}
			if writeError := os.WriteFile(
				main,
				[]byte("import './cause"+extension+"';\n"+graphReviewCycle),
				0o600,
			); writeError != nil {
				test.Fatal(writeError)
			}
			checked, loadError := load.Load([]string{main})
			if loadError != nil {
				test.Fatal(loadError)
			}
			_, lowerError := Lower(context.Background(), checked)
			var refusal *Refused
			if !errors.As(lowerError, &refusal) {
				test.Fatalf("want graph boundary refusal, got %v", lowerError)
			}
			offset := strings.LastIndex(source, probe.marker)
			if offset < 0 {
				test.Fatal("missing source marker")
			}
			before := source[:offset]
			line := strings.Count(before, "\n") + 1
			column := offset - strings.LastIndex(before, "\n")
			where := fmt.Sprintf("%s:%d:%d", cause, line, column)
			if refusal.Where != where ||
				refusal.What != probe.what ||
				refusal.Fix != "keep records, checked ObjectCalls and dynamic shapes outside graph adoption "+
					"(adamic/cycle-capable)" {
				test.Fatalf("got %#v, want %s with unchanged graph diagnostic", refusal, where)
			}
		})
	}
}
