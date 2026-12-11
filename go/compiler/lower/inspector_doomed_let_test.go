package lower

import (
	"errors"
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"os"
	"strings"
	"testing"
)

func inspectorLetFixture(test *testing.T) string {
	test.Helper()
	data, readError := os.ReadFile("../../tests/oracle/testdata/inspector_doomed_let.a")
	if readError != nil {
		test.Fatal(readError)
	}
	return string(data)
}

// Ruling: Adamic.md#modules.node-without-inspector.
func TestInspectorDoomedLetTscShape(test *testing.T) {
	test.Parallel()
	source := inspectorLetFixture(test)
	lowering, file := inspectorDoomedAnalysis(test, source)
	for _, name := range []string{"post", "disconnect"} {
		if root, _ := lowering.inspectorDoomedUse(inspectorDoomedNode(test, file, name, false)); root == nil {
			test.Fatalf("tsc shape %s must be doomed", name)
		}
	}
	if _, lowerSourceAsError := lowerSourceAs(test, source, ".ts"); lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
}

func inspectorLetRefused(test *testing.T, body string) {
	test.Helper()
	source := inspectorDoomedPrelude + "import type {Session} from 'inspector';\n" + body
	lowering, file := inspectorDoomedAnalysis(test, source)
	if root, _ := lowering.inspectorDoomedUse(inspectorDoomedNode(test, file, "post", false)); root != nil {
		test.Fatal("unclassified let must stay refused")
	}
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	var stop *NotYet
	if !errors.As(lowerSourceAsError, &stop) {
		test.Fatalf("control must stay NotYet: %v", lowerSourceAsError)
	}
}

func TestInspectorLetParameterStaysRefused(test *testing.T) {
	test.Parallel()
	inspectorLetRefused(
		test,
		"function run(other:Session):void { let active:Session|undefined=session; active=other; if(active) active.post('Profiler.stop'); }",
	)
}

func TestInspectorLetControlsStayRefused(test *testing.T) {
	test.Parallel()
	for name, body := range map[string]string{
		"imported":              "import {Session as Imported} from 'inspector'; function run():void { let active:Session|undefined=session; active=new Imported(); if(active) active.post('Profiler.stop'); }",
		"module":                "let active:Session|undefined=session; if(active) active.post('Profiler.stop');",
		"exported":              "export let active:Session|undefined=session; if(active) active.post('Profiler.stop');",
		"for of":                "function run(sessions:Session[]):void { let active:Session|undefined=session; for(active of sessions) {} if(active) active.post('Profiler.stop'); }",
		"declared for of":       "function run(sessions:(Session|undefined)[]):void { for(let active of sessions) { if(active) active.post('Profiler.stop'); active=session; } }",
		"for in":                "function run(sessions:Record<string,Session>):void { let active:Session|string|undefined=session; for(active in sessions) {} if(active && typeof active!=='string') active.post('Profiler.stop'); }",
		"coalesce":              "function run():void { let active:Session|undefined; active ??= session; if(active) active.post('Profiler.stop'); }",
		"bare reachable":        "function run():void { let active:Session|undefined; if(active) active.post('Profiler.stop'); }",
		"closure parameter":     "function run():void { let active:Session|undefined=session; function write(other:Session):void { active=other; } if(active) active.post('Profiler.stop'); }",
		"generator parameter":   "function run():void { let active:Session|undefined=session; function* write(other:Session):Generator<void> { active=other; yield; } if(active) active.post('Profiler.stop'); }",
		"logical or":            "function run():void { let active:Session|undefined; active ||= session; if(active) active.post('Profiler.stop'); }",
		"logical and":           "function run():void { let active:Session|undefined=session; active &&= session; if(active) active.post('Profiler.stop'); }",
		"destructure":           "function run(other:Session):void { let active:Session|undefined=session; [active]=[other]; if(active) active.post('Profiler.stop'); }",
		"object destructure":    "function run(other:Session):void { let active:Session|undefined=session; ({slot:active}={slot:other}); if(active) active.post('Profiler.stop'); }",
		"shorthand destructure": "function run(other:Session):void { let active:Session|undefined=session; ({active}={active:other}); if(active) active.post('Profiler.stop'); }",
		"array default target":  "function run(other:Session):void { let active:Session|undefined=session; [active=session]=[other]; if(active) active.post('Profiler.stop'); }",
		"object default target": "function run(other:Session):void { let active:Session|undefined=session; ({slot:active=session}={slot:other}); if(active) active.post('Profiler.stop'); }",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			inspectorLetRefused(test, body)
		})
	}
}

func TestInspectorLetNarrowedUse(test *testing.T) {
	test.Parallel()
	lowering, file := inspectorDoomedAnalysis(test, inspectorDoomedPrelude+
		"function run():void { let active:import('inspector').Session|undefined=session; if(active) active.post('Profiler.stop'); }")
	if root, _ := lowering.inspectorDoomedUse(inspectorDoomedNode(test, file, "post", false)); root == nil {
		test.Fatal("narrowed let must be doomed")
	}
}

// Ruling: Adamic.md#modules.node-without-inspector.
func TestInspectorLetOptionalStaysRefused(test *testing.T) {
	test.Parallel()
	inspectorLetRefused(
		test,
		"function run():void { let active:Session|undefined=session; active?.post('Profiler.stop'); }",
	)
}

// Ruling: Adamic.md#modules.node-without-inspector.
func TestInspectorBareLetDeclaredTypeRequired(test *testing.T) {
	test.Parallel()
	source := inspectorDoomedPrelude +
		"function run():void { let active:import('inspector').Session; function enable():void { active=session; } function stop():void { active.post('Profiler.stop'); } }"

	lowering, file := inspectorDoomedAnalysis(test, source)
	if root, _ := lowering.inspectorDoomedUse(inspectorDoomedNode(test, file, "post", false)); root != nil {
		test.Fatal("bare Session without declared undefined must stay refused")
	}
}

// Ruling: Adamic.md#modules.node-without-inspector.
func TestInspectorLetLanguageClosure(test *testing.T) {
	test.Parallel()
	source := `import 'node:process'; import type {Session} from 'inspector';
function run(): string {
 let active: Session;
 const stop = (): string => { active.post('Profiler.stop'); return 'posted'; };
 let answer: string;
 try { answer = stop(); } catch (error) { answer = error instanceof TypeError ? 'caught' : 'other'; }
 if (answer === 'never') {
 const inspector: typeof import('inspector') = require('inspector');
 const session = new inspector.Session();
 active = session;
 }
 return answer;
}
console.log(run());`
	lowering, file := inspectorDoomedAnalysis(test, source)
	if root, _ := lowering.inspectorDoomedUse(inspectorDoomedNode(test, file, "post", false)); root != nil {
		test.Fatal("Language closure must stay refused")
	}
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	var stop *NotYet
	if !errors.As(lowerSourceAsError, &stop) {
		test.Fatalf("Language closure must stay NotYet: %v", lowerSourceAsError)
	}
}

// Ruling: Adamic.md#modules.node-without-inspector.
func TestInspectorLetHatchesCheckBeforeTrap(test *testing.T) {
	test.Parallel()
	for name, hatch := range map[string]string{"nonnull": "activeSession!", "cast": "(activeSession as Session)"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			source := inspectorLetFixture(test)
			source = strings.ReplaceAll(source, ` | "stopping"`, "")
			source = strings.ReplaceAll(source, ` && activeSession !== "stopping"`, "")
			source = strings.ReplaceAll(source, `activeSession = "stopping";`, "")
			source = strings.Replace(
				source,
				"return disable();",
				hatch+".post('Profiler.stop'); return 'unreachable';",
				1,
			)
			program, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
			if lowerSourceAsError != nil {
				test.Fatal(lowerSourceAsError)
			}
			found := false
			for _, message := range program.Strings {
				if strings.Contains(message, "non-null") || strings.Contains(message, "cast") {
					found = true
					test.Log(message)
				}
			}
			if !found {
				test.Fatal("hatch must retain its own check before trap")
			}
		})
	}
}

// A non-null callee does not narrow the Session receiver inside its optional access.
func TestInspectorLetWrappedOptionalCalleeStaysRefused(test *testing.T) {
	test.Parallel()
	lowering, file := inspectorDoomedAnalysis(test, inspectorDoomedPrelude+
		"function run():void { let active:import('inspector').Session|undefined=session; function stop():void { (active?.post)!('Profiler.stop'); } }")
	call := inspectorDoomedNode(test, file, "post", false)
	for call.Kind != ast.KindCallExpression {
		call = call.Parent
	}
	if root, _ := lowering.inspectorDoomedUse(call); root != nil {
		test.Fatal("wrapped optional callee must not hide the receiver flow type")
	}
}

func TestInspectorLetParenthesizedCalleeKeepsReceiverFlow(test *testing.T) {
	test.Parallel()
	source := inspectorDoomedPrelude + `function run():void {
 let active:import('inspector').Session|undefined=session;
 function clear():void { active=undefined; }
 const stop=():void=>{
  // @ts-ignore: expose the receiver's actual union type to the admission predicate.
  (active.post)('Profiler.stop');
 };
}`
	lowering, file := inspectorDoomedAnalysis(test, source)
	member := inspectorDoomedNode(test, file, "post", false)
	if !lowering.includesUndefined(lowering.checker.GetTypeAtLocation(member.Expression())) {
		test.Fatal("pin requires an unnarrowed receiver")
	}
	call := member
	for call.Kind != ast.KindCallExpression {
		call = call.Parent
	}
	if lowering.nodeLibraryMember(call) != "node:inspector.Session.post" {
		test.Fatal("pin requires an inspector call")
	}
	if root, _ := lowering.inspectorDoomedUse(call); root != nil {
		test.Fatal("parenthesized callee must retain the receiver flow gate")
	}
}

// Ruling: Adamic.md#modules.node-without-inspector.
func TestInspectorLetDerivedWriteStaysRefused(test *testing.T) {
	test.Parallel()
	inspectorLetRefused(test, `function run():void {
 let other:Session|"stopping"|undefined;
 let active:Session|string[]|undefined;
 function enable():void { other=session; }
 function stop():void { other="stopping"; }
 function write():void { if(other === "stopping") active=other.split(''); }
 function post():void { if(active && !Array.isArray(active)) active.post('Profiler.stop'); }
 }`)
}
