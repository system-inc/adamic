package lower

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// Host 14 exercises captured cells and closures, not parser Node identities.
// Keep its actual selector output explicit instead of calling these trees.
func TestProgramRegionHost14MemberSites(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs("../../tests/typescript/fixtures/host/14_getCurrentDirectory.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	loaded, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	entry := loaded.Files()[0]
	typeChecker, release := loaded.Checker(context.Background(), entry)
	defer release()
	discovery, lowerCheckedError := lowerChecked(loaded, typeChecker, entry, nil, true, false)
	if lowerCheckedError != nil {
		test.Fatal(lowerCheckedError)
	}
	members := []string{}
	for local, selected := range discovery.programPlan.cells {
		if !selected {
			continue
		}
		name := discovery.result.Locals[local].Name
		at := loaded.Where(discovery.localNodes[local])
		label := typeChecker.TypeToStringEx(discovery.localTypes[local], nil, checker.TypeFormatFlagsNoTruncation, nil)
		members = append(members, fmt.Sprintf("cell %s: %s at %s", name, label, at))
		if name != "callback" && name != "value" {
			test.Fatalf("unexpected host member cell %s", name)
		}
	}
	// Allocation membership also uses contextual types, so the input callback
	// closure can be adopted even though its function declaration is not a member.
	built, lowerCheckedError := lowerChecked(loaded, typeChecker, entry, discovery.programPlan, false, false)
	if lowerCheckedError != nil {
		test.Fatal(lowerCheckedError)
	}
	closureMembers := map[int]bool{}
	inspect := func(node any) bool {
		if closure, ok := node.(ir.MakeClosure); ok &&
			(closure.ProgramRegion || built.result.Functions[closure.Function].ProgramRegion) {
			closureMembers[closure.Function] = true
		}
		return true
	}
	walk(built.result.Main, inspect)
	for _, function := range built.result.Functions {
		walk(function.Body, inspect)
	}
	for _, record := range discovery.closureRecords {
		if !closureMembers[record.function] {
			continue
		}
		label := typeChecker.TypeToStringEx(record.proven, nil, checker.TypeFormatFlagsNoTruncation, nil)
		members = append(members, fmt.Sprintf("closure %s at %s", label, loaded.Where(record.node)))
	}
	sort.Strings(members)
	for _, member := range members {
		test.Log(member)
	}
	if len(members) != 4 {
		test.Fatalf("host 14 member allocation sites %d, want two cells and two closures: %v", len(members), members)
	}
	cells, functions := 0, len(closureMembers)
	for _, selected := range discovery.programPlan.cells {
		if selected {
			cells++
		}
	}
	if cells != 2 || functions != 2 {
		test.Fatalf("selector allocation sites cells=%d closures=%d, want 2 and 2", cells, functions)
	}
	test.Logf(
		"selector selected type identities: %d; fixture 14 has no Node or NodeArray declarations or allocations",
		len(discovery.programPlan.types),
	)
}
