package whole_suite

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
	"github.com/system-inc/adamic/go/internal/compiler_census"
)

// A change is keyed under the policy its base and its tree hold: one that adds the compiler map and the product order
// to a base from before them is keyed by its own, and one that deletes the product order its base holds is refused,
// naming the file, though its tree's product test is the base's unchanged. Mutants: the base's files asked for as the
// tree's are, and the change that adds them refuses; the tree's missing file read as the base's, and the change that
// deletes the order opens.
func TestVerdictsPolicyKeysAChangeThatAddsTheProductOrderAndRefusesOneThatDeletesIt(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	before := made.Commit(map[string]string{
		"go.mod":               "module standin\n\ngo 1.21\n",
		"solo/solo.go":         "package solo\n",
		"solo/product_test.go": "package solo\n\nimport \"testing\"\n\nfunc TestProduct_Own(test *testing.T) {}\n",
	})
	opened := func(base string, candidate string) error {
		policy, policyError := policyOf(gate.Change{Base: base, Candidate: candidate,
			Repository: filepath.Join(made.Root, ".git")}, made.Root)
		if policyError != nil {
			test.Fatal(policyError)
		}
		_, openError := unit_key.Open(made.Root, closure.RunCommand, policy)
		return openError
	}
	adds := made.Commit(map[string]string{
		compiler_census.MapPath:   `{"version":1,"packages":{}}`,
		unit_key.ProductOrderPath: `{"version":1,"waits":{}}`,
	})
	if openError := opened(before, adds); openError != nil {
		test.Errorf("a change that adds the product order to a base without it is refused: %v", openError)
	}
	deletes := made.Commit(map[string]string{}, unit_key.ProductOrderPath)
	if openError := opened(adds, deletes); openError == nil ||
		!strings.Contains(openError.Error(), unit_key.ProductOrderPath) {
		test.Errorf("a change that deletes the product order ends %v, want an error naming %s", openError,
			unit_key.ProductOrderPath)
	}
}
