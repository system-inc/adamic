package lower

import (
	"errors"
	"fmt"
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const inspectorDoomedPrelude = "import 'node:process';\nconst inspector: typeof import('inspector') = require('inspector');\nconst session = new inspector.Session();\n"

func inspectorDoomedAnalysis(test *testing.T, source string) (*lowering, *ast.SourceFile) {
	test.Helper()
	program, err := load.Load([]string{writeAgreementSource(test, "main.ts", source)})
	if err != nil {
		test.Fatal(err)
	}
	checked, release := program.Checker(test.Context(), program.Files()[0])
	test.Cleanup(release)
	return &lowering{
		program:       program,
		checker:       checked,
		result:        &ir.Program{},
		this:          -1,
		functionIndex: -1,
	}, program.Files()[0]
}
func inspectorDoomedNode(test *testing.T, file *ast.SourceFile, name string, declaration bool) *ast.Node {
	test.Helper()
	var found *ast.Node
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if declaration && node.Kind == ast.KindVariableDeclaration && node.Name().Text() == name {
			found = node.Name()
		}
		if !declaration && node.Kind == ast.KindPropertyAccessExpression && node.Name().Text() == name {
			found = node
		}
		return node.ForEachChild(visit)
	}
	file.AsNode().ForEachChild(visit)
	if found == nil {
		test.Fatalf("missing %s", name)
	}
	return found
}
func TestInspectorOtherRequireBindingsAreNotDoomed(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"fs", "source-map-support"} {
		test.Run(name, func(test *testing.T) {
			l, file := inspectorDoomedAnalysis(
				test,
				"import 'node:process'; const value: typeof import('inspector') = require('"+name+"');",
			)
			if root, _ := l.inspectorDoomedBinding(
				inspectorDoomedNode(test, file, "value", true),
				map[*ast.Symbol]bool{},
			); root != nil {
				test.Fatalf("%s require must not create a doomed binding", name)
			}
		})
	}
}
func TestInspectorLetReceiverStaysRefused(test *testing.T) {
	test.Parallel()
	source := strings.Replace(inspectorDoomedPrelude, "const inspector:", "let inspector:", 1) +
		"session.post('Profiler.enable');"
	l, file := inspectorDoomedAnalysis(test, source)
	if root, _ := l.inspectorDoomedUse(inspectorDoomedNode(test, file, "post", false)); root != nil {
		test.Fatal("let receiver must not be doomed")
	}
	_, err := lowerSourceAs(test, source, ".ts")
	var stop *NotYet
	if !errors.As(err, &stop) || !strings.Contains(stop.What, "node:inspector.") {
		test.Fatalf("let receiver must stay refused: %v", err)
	}
}
func TestInspectorNonDoomedMergedMemberStaysNotYet(test *testing.T) {
	test.Parallel()
	l, file := inspectorDoomedAnalysis(
		test,
		"import type {Session} from 'node:inspector'; function use(session:Session):void{session.post('Profiler.enable');}",
	)
	err := l.mergedFieldRead(inspectorDoomedNode(test, file, "post", false))
	var stop *NotYet
	if !errors.As(err, &stop) || stop.What != "node:inspector.Session.post" {
		test.Fatalf("non-doomed Session.post must keep rule 800 NotYet, got %v", err)
	}
}
func TestInspectorImportedReceiverStaysRefused(test *testing.T) {
	test.Parallel()
	_, err := lowerSourceAs(
		test,
		"import * as inspector from 'node:inspector';const session=new inspector.Session();session.post('Profiler.enable');",
		".ts",
	)
	var stop *NotYet
	if !errors.As(err, &stop) || stop.What != "node:inspector.Session.post" {
		test.Fatalf("imported inspector must stay refused: %v", err)
	}
}
func TestInspectorFilesystemRequireStaysRefused(test *testing.T) {
	test.Parallel()
	_, err := lowerSourceAs(
		test,
		"import 'node:process'; const fs:typeof import('fs')=require('fs');fs.readFileSync('x');",
		".ts",
	)
	var stop *NotYet
	if !errors.As(err, &stop) || !strings.Contains(stop.What, "node:module.require") {
		test.Fatalf("fs require must stay refused: %v", err)
	}
}
func TestInspectorLetSessionStaysRefused(test *testing.T) {
	test.Parallel()
	_, err := lowerSourceAs(test, inspectorDoomedPrelude+
		"let activeSession: import('inspector').Session = session; const s=activeSession;s.disconnect();", ".ts")
	var stop *NotYet
	if !errors.As(err, &stop) || stop.What != "node:inspector.Session.disconnect" {
		test.Fatalf("let-derived session must stay refused: %v", err)
	}
}
func TestInspectorDoomedEscapedReadRefused(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"d1.ts", "d1-control.ts"} {
		test.Run(name, func(test *testing.T) {
			source, err := os.ReadFile(filepath.Join("testdata/inspector_doomed", name))
			if err != nil {
				test.Fatal(err)
			}
			_, err = lowerSourceAs(test, string(source), ".ts")
			var stop *NotYet
			if !errors.As(err, &stop) || stop.What != "reading session" {
				test.Fatalf("%s must stop at the ordinary read: want reading session, got %v", name, err)
			}
		})
	}
}
func TestInspectorDoomedHoistedReadKeepsDeadZone(test *testing.T) {
	test.Parallel()
	source, err := os.ReadFile("testdata/inspector_doomed/hoisted.ts")
	if err != nil {
		test.Fatal(err)
	}
	program, err := lowerSourceAs(test, string(source), ".ts")
	if err != nil {
		var stop *NotYet
		if errors.As(err, &stop) && stop.What == "reading session" {
			return
		}
		test.Fatal(err)
	}
	checked := false
	scan := func(node any) bool {
		if read, ok := node.(ir.Read); ok &&
			program.Locals[read.Local].Name == "session" &&
			program.DeadZoneMayThrow(read) {
			checked = true
		}
		return true
	}
	for _, function := range program.Functions {
		walk(function.Body, scan)
	}
	if !checked {
		test.Fatal("hoisted use lost its ordinary dead-zone read")
	}
}
func TestInspectorDoomedMemberValueHasPanic(test *testing.T) {
	test.Parallel()
	l, file := inspectorDoomedAnalysis(test, inspectorDoomedPrelude+"const post=session.post;")
	if err := l.declareModule(file.Statements.Nodes); err != nil {
		test.Fatal(err)
	}
	member := inspectorDoomedNode(test, file, "post", false)
	if err := l.mergedFieldRead(member); err != nil {
		test.Fatal(err)
	}
	value, handled, err := l.inspectorDoomedValue(member)
	effects, ok := value.(ir.Effects)
	if err != nil || !handled || !ok || len(effects.Body) != 2 {
		test.Fatalf("doomed member value lost its read-then-Panic: %#v %v %v", value, handled, err)
	}
	if _, ok := effects.Body[0].(ir.Evaluate); !ok {
		test.Fatal("ordinary read must precede Panic")
	}
	panic, ok := effects.Body[1].(ir.Panic)
	if !ok {
		test.Fatal("missing Panic")
	}
	const want = `node:inspector.Session.post was reached through session, whose require("inspector") throws on every host Adamic targets`
	if got := l.result.Strings[panic.Message.(ir.StringConstant).Index]; got != want {
		test.Fatalf("trap text: got %q want %q", got, want)
	}
	l.result.Main = []ir.Statement{ir.Evaluate{Value: value}}
	if err := l.checkInspectorDoomedContracts(); err != nil {
		test.Fatal(err)
	}
	l.result.Main = nil
	if err := l.checkInspectorDoomedContracts(); err == nil ||
		!strings.Contains(err.Error(), "compiler bug: skipped inspector contract") {
		test.Fatalf("lost trap must fail closed: %v", err)
	}
}
func TestInspectorDoomedMemberFormsNeverCall(test *testing.T) {
	test.Parallel()
	for _, form := range []string{
		"const post=session.post;",
		"session.post.bind(session);",
		"function accept(callback:(name:string)=>void):void{} accept(session.post);",
	} {
		test.Run(form, func(test *testing.T) {
			program, err := lowerSourceAs(test, inspectorDoomedPrelude+form, ".ts")
			if err != nil {
				var stop *NotYet
				var refused *Refused
				if !errors.As(err, &stop) && !errors.As(err, &refused) {
					test.Fatal(err)
				}
				return
			}
			seen := false
			scan := func(node any) bool {
				if panic, ok := node.(ir.Panic); ok {
					if text, ok := panic.Message.(ir.StringConstant); ok &&
						strings.Contains(program.Strings[text.Index], "throws on every host Adamic targets") {
						seen = true
					}
				}
				return true
			}
			walk(program.Main, scan)
			for _, f := range program.Functions {
				walk(f.Body, scan)
			}
			if !seen {
				test.Fatal("doomed member form lowered without its Panic")
			}
		})
	}
}
func TestInspectorDoomedEnableMeterSites(test *testing.T) {
	test.Parallel()
	prefix := "import 'node:process';\nfunction scope():void {\n let activeSession: import('inspector').Session | 'stopping' | undefined;\n let profilePath='';\n"
	source := prefix + strings.Repeat("\n", 1644-strings.Count(prefix, "\n")) + inspectorEnableCPUProfiler + "}\n"
	program, err := load.Load([]string{writeAgreementSource(test, "sys.ts", source)})
	if err != nil {
		test.Fatal(err)
	}
	checked, release := program.Checker(test.Context(), program.Files()[0])
	l := &lowering{program: program, checker: checked, result: &ir.Program{}}
	sites := map[string]bool{}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if !ast.IsExpressionNode(node) || ast.IsPartOfTypeNode(node) {
			return node.ForEachChild(visit)
		}
		if name := l.nodeLibraryMember(node); strings.HasPrefix(name, "node:inspector.Session") {
			site := filepath.Base(program.Where(node))
			sites[site] = true
			if root, _ := l.inspectorDoomedUse(node); root == nil {
				test.Errorf("not doomed: %s %s", site, name)
			}
			if err := l.nodeLibraryRefusal(node); err != nil {
				test.Errorf("meter site stays refused: %v", err)
			}
		}
		return node.ForEachChild(visit)
	}
	program.Files()[0].AsNode().ForEachChild(visit)
	release()
	got := []string{}
	for s := range sites {
		got = append(got, s)
	}
	slices.Sort(got)
	want := []string{
		"sys.ts:1651:32",
		"sys.ts:1651:42",
		"sys.ts:1655:29",
		"sys.ts:1655:33",
		"sys.ts:1655:43",
		"sys.ts:1656:13",
		"sys.ts:1656:21",
		"sys.ts:1658:13",
		"sys.ts:1658:21",
		"sys.ts:1659:17",
		"sys.ts:1659:25",
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		test.Fatalf("11 exact doomed meter sites: got %v want %v", got, want)
	}
	_, err = Lower(test.Context(), program)
	if err != nil {
		var stop *NotYet
		if !errors.As(err, &stop) || !strings.Contains(stop.Where, "sys.ts:1646:") {
			test.Fatalf("full enable shape must stop only at captured-let guard: %v", err)
		}
		test.Log(fmt.Sprintf("full guard: %v", err))
	}
	isolated := strings.Replace(
		source,
		" let activeSession: import('inspector').Session | 'stopping' | undefined;",
		"",
		1,
	)
	isolated = strings.Replace(
		isolated,
		"            if (activeSession) {\n                cb();\n                return false;\n            }",
		"\n\n\n",
		1,
	)
	isolated = strings.Replace(
		isolated,
		"                    activeSession = session;",
		"                    // isolated from the captured let",
		1,
	)
	if _, err := lowerSourceAs(test, isolated, ".ts"); err != nil {
		test.Fatalf("all 11 isolated sites must lower: %v", err)
	}
}

func TestInspectorDoomedDormantGenericsHaveNoObligation(test *testing.T) {
	test.Parallel()
	for name, source := range map[string]string{
		"session member": inspectorDoomedPrelude +
			"function unused<T>(value:T):T { session.post('Profiler.enable'); return value; }",
		"module member": "import 'node:process'; const inspector: typeof import('inspector')=require('inspector'); function unused<T>(value:T):T { const ctor=inspector.Session; return value; }",
	} {
		test.Run(name, func(test *testing.T) {
			if _, err := lowerSourceAs(test, source, ".ts"); err != nil {
				test.Fatalf("an uninstantiated generic must not acquire a built-use obligation: %v", err)
			}
		})
	}
}

func TestInspectorDoomedBuiltNodesMatchCover(test *testing.T) {
	test.Parallel()
	l, file := inspectorDoomedAnalysis(test, inspectorDoomedPrelude+"session.post('Profiler.enable');")
	member := inspectorDoomedNode(test, file, "post", false)
	for _, node := range []*ast.Node{member, member.Name()} {
		if err := l.nodeLibraryRefusal(node); err != nil {
			test.Fatal(err)
		}
	}
	if err := l.mergedFieldRead(member); err != nil {
		test.Fatal(err)
	}
	if len(l.inspectorSkippedContracts) != 0 {
		test.Fatal("the refusal scan recorded an expression not yet built")
	}
	if err := l.declareModule(file.Statements.Nodes); err != nil {
		test.Fatal(err)
	}
	l.inspectorRecordBuiltUse(member.Name())
	l.inspectorRecordBuiltUse(member)
	if len(l.inspectorSkippedContracts) != 1 || l.inspectorSkippedContracts[member] != 0 {
		test.Fatal("member name and access must record the same pending AST node")
	}
	call := member.Parent
	if call.Kind != ast.KindCallExpression {
		test.Fatal("expected the call above the member")
	}
	value, handled, err := l.inspectorDoomedValue(call)
	if err != nil || !handled {
		test.Fatalf("call trap: %v %v", handled, err)
	}
	if l.inspectorSkippedContracts[member] == 0 ||
		l.inspectorSkippedContracts[call] != l.inspectorSkippedContracts[member] {
		test.Fatal("the outer call's cover walk missed its recorded callee property")
	}
	l.result.Main = []ir.Statement{ir.Evaluate{Value: value}}
	if err := l.checkInspectorDoomedContracts(); err != nil {
		test.Fatal(err)
	}
}

func TestInspectorDoomedDirectMemberRequiresPanic(test *testing.T) {
	test.Parallel()
	l, file := inspectorDoomedAnalysis(
		test,
		"import 'node:process'; const inspector: typeof import('inspector')=require('inspector'); const ctor=inspector.Session;",
	)
	if err := l.declareModule(file.Statements.Nodes); err != nil {
		test.Fatal(err)
	}
	member := inspectorDoomedNode(test, file, "Session", false)
	value, err := l.property(member) // Deliberately bypass value's terminal trap.
	if err != nil {
		test.Fatalf("direct member road: %v", err)
	}
	l.result.Main = []ir.Statement{ir.Evaluate{Value: value}}
	if err := l.checkInspectorDoomedContracts(); err == nil ||
		!strings.Contains(err.Error(), "skipped inspector contract without its doomed-use Panic") {
		test.Fatalf("an ordinary member road escaped the guard: %v", err)
	}
}

func TestInspectorDoomedValueHookRequired(test *testing.T) {
	test.Parallel()
	_, err := lowerSourceAs(
		test,
		"import 'node:process'; const inspector: typeof import('inspector')=require('inspector'); const ctor=inspector.Session;",
		".ts",
	)
	if err != nil {
		test.Fatalf("value-road lowering: %v", err)
	}
}
