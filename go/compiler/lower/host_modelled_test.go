package lower

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/load"
)

// tsc's two throwing requires, each in the form sys.ts writes it, lower whole: 1597's cast of
// require("source-map-support") before install, which checks nothing and emits no check, and 1619's
// computed require returned as a ModuleImportResult's module, where no member typed any reaches the
// return. Each holds its throw once, as head 2's fixtures do. Mutant: hostModelledNever answering
// false, under which 1597 stops at the cast and 1619 at the return (host_modelled.mutant.md).
func TestHostModelledNeverCrossesTheRules(test *testing.T) {
	test.Parallel()
	for _, one := range []struct{ name, holds string }{
		{"source-map-support-cast", `Operation:"host_require_missing"`},
		{"computed-return", `Name:"require_javascript"`},
	} {
		test.Run(one.name, func(test *testing.T) {
			test.Parallel()
			source, readError := os.ReadFile(filepath.Join("testdata/commonjs_reasons", one.name+".ts"))
			if readError != nil {
				test.Fatal(readError)
			}
			program, lowerSourceAsError := lowerSourceAs(test, string(source), ".ts")
			if lowerSourceAsError != nil {
				test.Fatal(lowerSourceAsError)
			}
			dump := fmt.Sprintf("%#v", program)
			if held := strings.Count(dump, one.holds); held != 1 {
				test.Fatalf("want %s once, got %d", one.holds, held)
			}
			if strings.Contains(dump, "CheckedCast") || strings.Contains(dump, `Name:"checked_class_cast"`) {
				test.Fatal("a cast of a value modelled never emits a check")
			}
		})
	}
}

// The rules read the audit's answer for the expression, never require's name or type, so a counted
// require keeps its any: a cast of require("fs") still stops at the cast, and a member typed any beside
// a modelled-never one still stops the return, at that member (Language's condition on #3sh9398). A
// return of `{ m: require("fs") }` stops at the require's own reason, as it does today, with the any
// relation still recorded beside it (TestHostModelledNeverJudgesACountedMember).
func TestHostModelledNeverLaundersNoAny(test *testing.T) {
	test.Parallel()
	for _, one := range []struct{ name, want string }{
		{"fs-cast", "a cast the runtime can't check"},
		{"computed-return-any-sibling", "a member typed any (name) related to string at the return site"},
		{"fs-return", "node:module.require"},
	} {
		test.Run(one.name, func(test *testing.T) {
			test.Parallel()
			source, readError := os.ReadFile(filepath.Join("testdata/commonjs_reasons", one.name+".ts"))
			if readError != nil {
				test.Fatal(readError)
			}
			_, lowerSourceAsError := lowerSourceAs(test, string(source), ".ts")
			var refused *Refused
			var pending *NotYet
			if !errors.As(lowerSourceAsError, &refused) && !errors.As(lowerSourceAsError, &pending) ||
				!strings.Contains(lowerSourceAsError.Error(), one.want) {
				test.Fatalf("want a stop with %q, got %v", one.want, lowerSourceAsError)
			}
		})
	}
}

// The require of fs stops the walk with its own reason before the program hears the any relation, so
// the stop alone can't show the relation was judged. The relation rule's record can: a member holding a
// counted require is related to its typed slot like any other member typed any.
func TestHostModelledNeverJudgesACountedMember(test *testing.T) {
	test.Parallel()
	source, readError := os.ReadFile(filepath.Join("testdata/commonjs_reasons", "fs-return.ts"))
	if readError != nil {
		test.Fatal(readError)
	}
	path := writeAgreementSource(test, "main.ts", string(source))
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	var file *ast.SourceFile
	for _, candidate := range program.Files() {
		if program.FileName(candidate) == path {
			file = candidate
		}
	}
	if file == nil {
		test.Fatal("missing main file")
	}
	checked, release := program.Checker(context.Background(), file)
	defer release()
	lowering := &lowering{checker: checked, program: program}
	if refuseError := lowering.refuse(
		file,
	); refuseError == nil || !strings.Contains(refuseError.Error(), "node:module.require") {
		test.Fatalf("want the require's own reason, got %v", refuseError)
	}
	var pending *NotYet
	if !errors.As(lowering.refusal.deferred, &pending) ||
		pending.What != "a member typed any (m) related to {} at the return site" {
		test.Fatalf(
			"want the any relation recorded for the counted require's member, got %v",
			lowering.refusal.deferred,
		)
	}
}
