package lower

// A probe pin, never for main (#wavembw, wall 12, D): checkCountTargetsCalled's Echo on tsc's first link was
// every_3436, a generic instance whose unit, core.ts's every, was trapped, yet its body wasn't the stub. Does a trap
// of a generic function's unit stub every instance of it, by either road: a body's own trap (firstLinkBody, which
// stubs its own index and what its lowering made), or a whole-program pass's (firstLinkStubUnit, every function
// functionNodes places inside the unit)?

import (
	"context"
	"regexp"
	"testing"

	"github.com/system-inc/adamic/internal/load"
)

// w12InstanceRows lowers source in trap mode and holds every instance of the generic function name to the stub
// once its unit is trapped, logging each instance: its index, whether functionNodes holds it, and its body.
func w12InstanceRows(t *testing.T, source, name string) {
	t.Helper()
	loaded, err := load.Load([]string{writeAgreementSource(t, "main.ts", source)})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	entry := loaded.Files()[0]
	check, release := loaded.Checker(context.Background(), entry)
	t.Cleanup(release)
	built, err := lowerCheckedWithCycleTypes(loaded, check, entry, nil, false, false, ModuleFormatEcmaScript, true, nil)
	if err != nil {
		t.Fatalf("lowering: %v", err)
	}
	for _, row := range built.traps {
		t.Logf("trap: %+v", row)
	}
	for _, abandoned := range built.result.TrapJudgmentsAbandoned {
		t.Logf("abandoned: %+v", abandoned)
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
		t.Logf("instance %d %s: functionNodes holds it %t, unit trapped %t, stub %t, body %d statements", index, function.Name, held && declaration != nil, trapped, stub, len(function.Body))
		if trapped && !stub {
			unstubbed++
			t.Errorf("instance %d %s lies in a trapped unit, yet its body isn't the stub (functionNodes holds it: %t)", index, function.Name, held && declaration != nil)
		}
	}
	t.Logf("%d instances of %s, %d unstubbed in a trapped unit", instances, name, unstubbed)
	if instances < 2 {
		t.Fatalf("%d instances of %s, want at least two", instances, name)
	}
}

// A body's own trap: nest instantiates itself at T[] inside its own body, so its instances lower one inside another
// until the 33rd is refused (maximumGenericDepth), which traps the 32nd's body, and so the unit nest. Every outer
// instance was mid-lowering then, and finishes after.
func TestW12InstancesOfABodyTrappedGenericAreStubbed(t *testing.T) {
	t.Parallel()
	w12InstanceRows(t, "function nest<T>(value: T, depth: number): number {\n\tif (depth <= 0) {\n\t\treturn 0;\n\t}\n\treturn 1 + nest<T[]>([value], depth - 1);\n}\nconsole.log(`${nest(1, 3)}`);\n", "nest")
}

// Two instances lowered one after the other, number's then string's, whose body casts a readonly array writable,
// a stop on tsc (semver.ts:287:34, met by findCycles there): whichever road traps the unit first, every instance must
// be the stub, the one lowered before the trap included. The rows logged say which road it was.
func TestW12EarlierInstanceOfABodyTrappedGenericIsStubbed(t *testing.T) {
	t.Parallel()
	w12InstanceRows(t, "function first<T>(items: readonly T[]): T {\n\tconst all = items as T[];\n\tall.push(items[0]);\n\treturn all[0];\n}\nconsole.log(`${first([1, 2])}`);\nconsole.log(first(['a', 'b']));\n", "first")
}

// A whole-program pass's trap: live captures its parameter c, of type T, in read. For T unknown the cycle finder
// stops at c, as TestFirstLinkLiveCapturedVariableIsStillJudged's live does, which traps the unit live, instances
// for unknown and number both.
func TestW12InstancesOfAPassTrappedGenericAreStubbed(t *testing.T) {
	t.Parallel()
	w12InstanceRows(t, "function live<T>(c: T): number {\n\tconst read = (): T => c;\n\treturn read() === undefined ? 0 : 1;\n}\nconsole.log(`${live<unknown>(0) + live<number>(1)}`);\n", "live")
}
