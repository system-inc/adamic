package native

import (
	"fmt"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// firstLinkTrapped is a program as a first-link lowering leaves one: main is one trap, and Traps holds its row.
func firstLinkTrapped() *ir.Program {
	return &ir.Program{
		Source:  "trapped.a",
		Strings: []string{"NotYet: Math.random at trapped.a:1:1"},
		Main:    []ir.Statement{ir.Panic{Message: ir.StringConstant{Index: 0}, Trap: true}},
		Traps: []ir.Trap{{
			Kind:   "NotYet",
			Reason: "Math.random",
			Site:   "trapped.a:1:1",
			Unit:   "trapped.a module",
			Phase:  "Statement",
		}},
	}
}

// firstLinkRefusal is what run panicked with, or "" when it returned.
func firstLinkRefusal(run func()) (refusal string) {
	defer func() {
		if recovered := recover(); recovered != nil {
			refusal = fmt.Sprint(recovered)
		}
	}()
	run()
	return ""
}

// A program lowered in first-link trap mode becomes C only where the build's options set FirstLinkTraps, which
// only go/command/adamic_first_link does (TestFirstLinkTrapsOptionHasOneDoor): every road from an ir.Program to C
// refuses it otherwise, naming its first trap, and the same program without its Traps is written as ever. Its build
// with the option is TestFirstLinkTrapRunsUpToTheStop's (go/compiler/lower). Mutant: cProgram's refusal dropped, and
// every road writes the trapped program's C.
func TestFirstLinkTrapProgramIsRefusedByTheNativeEmitter(test *testing.T) {
	test.Parallel()
	const want = "native: compiler bug: a first-link program, lowered in trap mode, builds only through go/command/adamic_first_link (first trap: trapped.a:1:1 Math.random)"
	roads := []struct {
		name string
		run  func()
	}{
		{"C", func() { C(firstLinkTrapped()) }},
		{
			"CWithOptions",
			func() { CWithOptions(firstLinkTrapped(), EmitOptions{Options: native_runtime.Options{Sanitize: true}}) },
		},
		// A road that returns an error instead of refusing panics with it, so its text is the refusal compared below.
		{"Wasi", func() {
			if _, wasiError := Wasi(firstLinkTrapped(), -1); wasiError != nil {
				panic(wasiError)
			}
		}},
		{"WasiExports", func() {
			if _, wasiExportsError := WasiExports(firstLinkTrapped(), nil); wasiExportsError != nil {
				panic(wasiExportsError)
			}
		}},
		{"TSGoC", func() {
			if _, tsGoCError := TsGoC(firstLinkTrapped()); tsGoCError != nil {
				panic(tsGoCError)
			}
		}},
	}
	for _, road := range roads {
		if got := firstLinkRefusal(road.run); got != want {
			test.Errorf("%s: panicked with %q, want %q", road.name, got, want)
		}
	}
	ordinary := firstLinkTrapped()
	ordinary.Traps = nil
	source := ""
	if got := firstLinkRefusal(
		func() { source = C(ordinary) },
	); got != "" || !strings.Contains(source, "adamic_first_link_trap(") {
		test.Errorf(
			"the program without its Traps: panicked with %q, C %q; want its C, with the trap's call",
			got,
			source,
		)
	}
}
