package oracle

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/tests/helpers/listed_program"
)

// loweredListed is program checked and lowered, as lowered does it, for a recipe whose product names listed. One an
// edit could change and leave the product's key still fails the test (listed_program.Checked).
func loweredListed(test *testing.T, listed []string, program string) (*ir.Program, error) {
	test.Helper()
	return lowered(test, listed_program.Checked(test, repository, listed, program))
}
