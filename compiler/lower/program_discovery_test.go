package lower

import (
	"context"
	"github.com/system-inc/adamic/compiler/load"
	"path/filepath"
	"reflect"
	"testing"
)

func TestProgramDiscoveryAllocationIdentities(test *testing.T) {
	test.Parallel()
	loaded, loadError := load.Load([]string{
		filepath.Join("..", "..", "internal", "oracle", "testdata", "arguments_length_extended.a"),
	})
	if loadError != nil {
		test.Fatal(loadError)
	}
	entry := loaded.Files()[0]
	check, release := loaded.Checker(context.Background(), entry)
	defer release()
	first, lowerCheckedError := lowerChecked(loaded, check, entry, nil, true, false)
	if lowerCheckedError != nil {
		test.Fatal(lowerCheckedError)
	}
	second, lowerCheckedError := lowerChecked(loaded, check, entry, nil, true, false)
	if lowerCheckedError != nil {
		test.Fatal(lowerCheckedError)
	}
	firstPlan, secondPlan := first.programPlan, second.programPlan
	if !reflect.DeepEqual(firstPlan.types, secondPlan.types) ||
		!reflect.DeepEqual(firstPlan.cells, secondPlan.cells) ||
		!reflect.DeepEqual(firstPlan.functions, secondPlan.functions) ||
		!reflect.DeepEqual(firstPlan.classes, secondPlan.classes) {
		test.Fatal("repeated discovery changed membership")
	}
	test.Logf(
		"same-input discovery membership stable: types=%d locals=%d functions=%d classes=%d",
		len(firstPlan.types),
		len(firstPlan.cells),
		len(firstPlan.functions),
		len(firstPlan.classes),
	)
	if !reflect.DeepEqual(firstPlan.identities, secondPlan.identities) {
		test.Fatal("repeated discovery changed allocation identities")
	}
	built, lowerCheckedError := lowerChecked(loaded, check, entry, firstPlan, false, false)
	if lowerCheckedError != nil {
		test.Fatal(lowerCheckedError)
	}
	if !reflect.DeepEqual(programAllocationIdentities(built.result), firstPlan.identities) {
		test.Fatal("final lowering changed allocation identities")
	}
}
