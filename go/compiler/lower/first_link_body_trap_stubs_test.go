package lower

// A trap of a generic function's unit stubs every instance of it, by either road: a body's own trap
// (firstLinkBody, firstLinkStubPlaced) or a whole-program pass's (firstLinkStubUnit), the instances lowered
// before the trap and the ones still lowering when it fell among them (#wavembw, wall 12 D).

import (
	"context"
	"regexp"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
)

// firstLinkInstanceStubs lowers source in trap mode and holds every instance of the generic function name to the stub
// once its unit is trapped, logging each instance: its index, whether functionNodes holds it, and its body.
func firstLinkInstanceStubs(test *testing.T, source, name string) {
	test.Helper()
	loaded, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", source)})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	entry := loaded.Files()[0]
	check, release := loaded.Checker(context.Background(), entry)
	test.Cleanup(release)
	built, lowerCheckedWithCycleTypesError := lowerCheckedWithCycleTypes(
		loaded,
		check,
		entry,
		nil,
		false,
		false,
		ModuleFormatEcmaScript,
		true,
		nil,
	)
	if lowerCheckedWithCycleTypesError != nil {
		test.Fatalf("lowering: %v", lowerCheckedWithCycleTypesError)
	}
	for _, row := range built.traps {
		test.Logf("trap: %+v", row)
	}
	for _, abandoned := range built.result.TrapJudgmentsAbandoned {
		test.Logf("abandoned: %+v", abandoned)
	}
	instance := regexp.MustCompile("^" + name + "_[0-9]+$")
	instances, unstubbed := 0, 0
	for index, function := range built.result.Functions {
		if !instance.MatchString(function.Name) {
			continue
		}
		instances++
		declaration, held := built.functionNodes[index]
		trapped := false
		if declaration != nil {
			_, trapped = built.firstLinkTrappedAt(declaration)
		}
		stub := firstLinkStubBody(function.Body)
		test.Logf(
			"instance %d %s: functionNodes holds it %t, unit trapped %t, stub %t, body %d statements",
			index,
			function.Name,
			held && declaration != nil,
			trapped,
			stub,
			len(function.Body),
		)
		if trapped && !stub {
			unstubbed++
			test.Errorf(
				"instance %d %s lies in a trapped unit, yet its body isn't the stub (functionNodes holds it: %t)",
				index,
				function.Name,
				held && declaration != nil,
			)
		}
	}
	test.Logf("%d instances of %s, %d unstubbed in a trapped unit", instances, name, unstubbed)
	if instances < 2 {
		test.Fatalf("%d instances of %s, want at least two", instances, name)
	}
}

// A body's own trap: nest instantiates itself at T[] inside its own body, so its instances lower one inside another
// until the 33rd is refused (maximumGenericDepth), which traps the 32nd's body, and so the unit nest. Every outer
// instance was mid-lowering then: each meets the trapped unit in the code it has left to lower, its call's
// arguments (firstLinkInside), and traps in its own body. An outer instance with no code left past the inner call
// would write its real body back over the stub as it returned, which firstLinkBody's return path stubs again; no
// row here makes one, since an instance's call lowers its arguments after the instantiation, and a call with none
// leaves its type parameter unread, so every instance is one.
func TestFirstLinkBodyTrapStubsInstancesStillLowering(test *testing.T) {
	test.Parallel()
	firstLinkInstanceStubs(
		test,
		"function nest<T>(value: T, depth: number): number {\n\tif (depth <= 0) {\n\t\treturn 0;\n\t}\n\treturn 1 + nest<T[]>([value], depth - 1);\n}\nconsole.log(`${nest(1, 3)}`);\n",
		"nest",
	)
}

// An instance lowered whole before another instance of the same declaration traps in its own body: pick<number>
// instantiates pick<Grow<number>>, which is pick<number> again, so it lowers whole at the first call. pick<string>
// instantiates pick<string[]>, which instantiates pick<string[][]>, on until the 33rd is refused
// (maximumGenericDepth), which traps the 32nd's body, and so the unit pick, after pick<number> had finished.
// Mutant (first-link-body-trap-stubs.mutants.md, A): a body trap stubbing only what its own lowering made, from the
// index it began at, and pick_0 keeps its real body inside the trapped pick.
func TestFirstLinkBodyTrapStubsAnEarlierInstance(test *testing.T) {
	test.Parallel()
	firstLinkInstanceStubs(
		test,
		"type Grow<T> = T extends number ? number : T[];\nfunction pick<T>(items: T[], depth: number): number {\n\tif (depth <= 0) {\n\t\treturn items.length;\n\t}\n\treturn 1 + pick<Grow<T>>([], depth - 1);\n}\nconsole.log(`${pick<number>([1], 2)}`);\nconsole.log(`${pick<string>(['a'], 2)}`);\n",
		"pick",
	)
}

// A whole-program pass's trap: live captures its parameter c, of type T, in read. For T unknown the cycle finder
// stops at c, as TestFirstLinkLiveCapturedVariableIsStillJudged's live does, which traps the unit live, instances
// for unknown and number both.
func TestFirstLinkPassTrapStubsEveryInstance(test *testing.T) {
	test.Parallel()
	firstLinkInstanceStubs(
		test,
		"function live<T>(c: T): number {\n\tconst read = (): T => c;\n\treturn read() === undefined ? 0 : 1;\n}\nconsole.log(`${live<unknown>(0) + live<number>(1)}`);\n",
		"live",
	)
}
