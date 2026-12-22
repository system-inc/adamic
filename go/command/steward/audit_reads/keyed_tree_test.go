package audit_reads

import (
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
	"github.com/system-inc/adamic/go/internal/compiler_census"
)

// A checkout with a product test whose product order is gone is refused, naming the file, and never audited as one
// whose product tests wait on nothing; the same checkout with the order opens. Mutant: a missing file read as a product
// order that holds no waits, and the checkout without one opens.
func TestOpenKeysRefusesACheckoutThatLostItsProductOrder(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(map[string]string{
		"go.mod":                  "module example.test/m\n\ngo 1.21\n",
		"solo/solo.go":            "package solo\n",
		"solo/product_test.go":    "package solo\n\nimport \"testing\"\n\nfunc TestProduct_Own(test *testing.T) {}\n",
		compiler_census.MapPath:   `{"version":1,"packages":{}}`,
		unit_key.ProductOrderPath: `{"version":1,"waits":{}}`,
	})
	if _, openError := OpenKeys(repository.Root, ""); openError != nil {
		test.Fatalf("OpenKeys refused a checkout with both files: %v", openError)
	}
	repository.Commit(map[string]string{}, unit_key.ProductOrderPath)
	if _, openError := OpenKeys(repository.Root, ""); openError == nil ||
		!strings.Contains(openError.Error(), unit_key.ProductOrderPath) {
		test.Errorf("OpenKeys said %v of a checkout with no product order, want an error naming %s", openError,
			unit_key.ProductOrderPath)
	}
}
