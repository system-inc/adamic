package lower

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// Node itself supplies the methods that fs.d.ts contributes to Stats through
// its merged interface. Reading one uses the host method lowering.
func TestMergedNodeStatsUsesHostMethod(test *testing.T) {
	test.Parallel()
	program := lowersAndAgreesWithNodeAs(test, `import { statSync, type Stats } from "node:fs";
const entry: Stats = statSync("/");
console.log(String(entry.isDirectory()));`, ".ts")
	if program.CheckedFields["isDirectory"] {
		test.Fatal("Stats.isDirectory was treated as a checked program merge")
	}
}

// Mutant run and restored: removing the rule 800 check returns the callable-contract
// Refused here. The module scan visits post before the ordinary rule walk reaches new.
func TestMergedHostMemberUsesNodeNotYet(test *testing.T) {
	test.Parallel()
	source := `import * as inspector from "node:inspector";
const session = new inspector.Session();
session.post("Profiler.enable", () => {});`
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	var stop *NotYet
	want := "main.ts:3:1: stage 0 can't lower node:inspector.Session.post yet"
	if !errors.As(lowerSourceAsError, &stop) || !strings.HasSuffix(lowerSourceAsError.Error(), want) {
		test.Fatalf("want %s, got %v", want, lowerSourceAsError)
	}
}

func TestMergedHostProgramCallableKeepsContract(test *testing.T) {
	test.Parallel()
	source := `class Session {}
interface Session {
 post(method: string): void;
 post(method: number): void;
}
function use(session: Session): void {
 session.post("Profiler.enable");
}`
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	var stop *Refused
	want := "main.ts:7:2: Adamic 0.1 refuses a checked view with a callable contract; prove the callable body rather than asserting its signature"
	if !errors.As(lowerSourceAsError, &stop) || !strings.HasSuffix(lowerSourceAsError.Error(), want) {
		test.Fatalf("want %s, got %v", want, lowerSourceAsError)
	}
}

// No registered bundled member reaches mergedFieldRead's contract path without an
// augmentation: EventEmitter inherits its methods and Buffer has no merged class.
// Augment the real, implemented Hash.update member to exercise the nil answer from
// rule 800. Its callable contract remains refused, exactly as before #nv1wemp.
// Mutant run and restored: returning rule 800's answer unconditionally bypasses
// that contract and makes this pin red. The ordinary host call still agrees with Node.
func TestMergedHostImplementedMemberKeepsContract(test *testing.T) {
	test.Parallel()
	source := `import { createHash } from "node:crypto";
declare module "node:crypto" {
 interface Hash { update(data: string): this; }
}
console.log(createHash("sha256").update("a").digest("hex"));`
	path := writeAgreementSource(test, "main.ts", source)
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	checked, release := program.Checker(context.Background(), file)
	defer release()
	lowering := lowering{program: program, checker: checked, result: &ir.Program{}}
	var read *ast.Node
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindPropertyAccessExpression && node.Name().Text() == "update" {
			read = node
		}
		return node.ForEachChild(visit)
	}
	file.AsNode().ForEachChild(visit)
	if read == nil {
		test.Fatal("missing Hash.update read")
	}
	field := checked.GetSymbolAtLocation(read.Name())
	if field == nil || initializedClassMember(field) || !nodeLibraryMemberImplemented(field) {
		test.Fatal("Hash.update must be implemented and still need the merged-member proof")
	}
	if nodeLibraryRefusalError := lowering.nodeLibraryRefusal(read); nodeLibraryRefusalError != nil {
		test.Fatalf("implemented host member: %v", nodeLibraryRefusalError)
	}
	var stop *Refused
	mergedFieldReadError := lowering.mergedFieldRead(read)
	want := "main.ts:5:13: Adamic 0.1 refuses a checked view with a callable contract; prove the callable body rather than asserting its signature"
	if !errors.As(mergedFieldReadError, &stop) ||
		filepath.Base(stop.Where) != "main.ts:5:13" ||
		!strings.HasSuffix(mergedFieldReadError.Error(), want) {
		test.Fatalf("want %s, got %v", want, mergedFieldReadError)
	}
	_, lowerError := Lower(context.Background(), program)
	if !errors.As(lowerError, &stop) || !strings.HasSuffix(lowerError.Error(), want) {
		test.Fatalf("whole lowering: want %s, got %v", want, lowerError)
	}
	lowersAndAgreesWithNodeAs(test, `import { createHash } from "node:crypto";
console.log(createHash("sha256").update("a").digest("hex"));`, ".ts")
}
