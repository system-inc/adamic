package unit_key

import (
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/internal/compiler_census"
)

// Open refuses a tree that holds a product test and has no compiler map or no product order of its own, missing, empty
// or holding no packages or waits object, and names each; one whose object is there and empty is a file that says none.
// The base's files are never asked for, whatever they hold, and never stand in for the tree's. A tree with no
// product test may have neither, and only a function go could run as one is a product test: one behind a build
// constraint counts, and a method, a name in a string, and a file under testdata don't. Mutants: the refusal never
// made, and every row that wants one opens; the compiler map never asked for, and the row without it opens; the base's
// product order asked for too, and the row whose base is from before the files refuses; the base's product order
// standing in for the tree's, and the row whose change deleted it opens; a file that names the prefix taken for a
// product test, and the string and the method refuse; testdata read, and its row refuses; a file that doesn't parse
// read as holding none, and its refusal is go's own, which names no policy file; an order with no waits object read as
// one whose waits are empty, and its three rows open; a map with no packages object read so, and its two rows open.
func TestATreeWithAProductTestNeedsItsOwnCompilerMapAndProductOrder(test *testing.T) {
	test.Parallel()
	const compilerMap = `{"version":1,"packages":{}}`
	const productOrder = `{"version":1,"waits":{}}`
	const productTest = "package solo\n\nimport \"testing\"\n\nfunc TestProduct_Own(test *testing.T) {}\n"
	soloProduct := map[string]string{"solo/product_test.go": productTest}
	for _, row := range []struct {
		name   string
		files  map[string]string
		policy Policy
		// refused are the parts the refusal says, none when the tree opens.
		refused []string
	}{
		{name: "no product test and neither file", files: map[string]string{}},
		{
			name:    "a product test and neither file",
			files:   soloProduct,
			refused: []string{compiler_census.MapPath, ProductOrderPath, "solo/product_test.go TestProduct_Own"},
		},
		{
			name:    "no product order",
			files:   soloProduct,
			policy:  Policy{CandidateCompilerMap: []byte(compilerMap)},
			refused: []string{"the tree's " + ProductOrderPath + " is missing or holds no waits object:"},
		},
		{
			name:    "no compiler map",
			files:   soloProduct,
			policy:  Policy{CandidateProductOrder: []byte(productOrder)},
			refused: []string{"the tree's " + compiler_census.MapPath + " is missing or holds no packages object:"},
		},
		{
			name:  "a product order of no bytes",
			files: soloProduct,
			policy: Policy{
				CandidateCompilerMap:  []byte(compilerMap),
				CandidateProductOrder: []byte{},
			},
			refused: []string{ProductOrderPath},
		},
		{
			name:  "a product order that is an empty object",
			files: soloProduct,
			policy: Policy{
				CandidateCompilerMap:  []byte(compilerMap),
				CandidateProductOrder: []byte(`{}`),
			},
			refused: []string{"the tree's " + ProductOrderPath + " is missing or holds no waits object:"},
		},
		{
			name:  "a product order that is null",
			files: soloProduct,
			policy: Policy{
				CandidateCompilerMap:  []byte(compilerMap),
				CandidateProductOrder: []byte(`null`),
			},
			refused: []string{ProductOrderPath},
		},
		{
			name:  "a product order whose waits are null",
			files: soloProduct,
			policy: Policy{
				CandidateCompilerMap:  []byte(compilerMap),
				CandidateProductOrder: []byte(`{"version":1,"waits":null}`),
			},
			refused: []string{ProductOrderPath},
		},
		{
			name:  "a compiler map that is an empty object",
			files: soloProduct,
			policy: Policy{
				CandidateCompilerMap:  []byte(`{}`),
				CandidateProductOrder: []byte(productOrder),
			},
			refused: []string{"the tree's " + compiler_census.MapPath + " is missing or holds no packages object:"},
		},
		{
			name:  "a compiler map whose packages are null",
			files: soloProduct,
			policy: Policy{
				CandidateCompilerMap:  []byte(`{"version":1,"packages":null}`),
				CandidateProductOrder: []byte(productOrder),
			},
			refused: []string{compiler_census.MapPath},
		},
		{
			name:  "a base whose files are empty objects, and a change that repairs them",
			files: soloProduct,
			policy: Policy{
				BaseCompilerMap:       []byte(`{}`),
				CandidateCompilerMap:  []byte(compilerMap),
				BaseProductOrder:      []byte(`{}`),
				CandidateProductOrder: []byte(productOrder),
			},
		},
		{
			name:   "no product test, and files that are empty objects",
			files:  map[string]string{},
			policy: Policy{CandidateCompilerMap: []byte(`{}`), CandidateProductOrder: []byte(`{}`)},
		},
		{
			name:  "a base from before the files, and a change that adds them",
			files: soloProduct,
			policy: Policy{
				CandidateCompilerMap:  []byte(compilerMap),
				CandidateProductOrder: []byte(productOrder),
			},
		},
		{
			name:  "a change that deletes the product order its base holds",
			files: soloProduct,
			policy: Policy{
				BaseCompilerMap:      []byte(compilerMap),
				CandidateCompilerMap: []byte(compilerMap),
				BaseProductOrder:     []byte(productOrder),
			},
			refused: []string{ProductOrderPath},
		},
		{
			name: "a product test behind a build constraint",
			files: map[string]string{
				"solo/product_test.go": "//go:build never\n\n" + productTest,
			},
			refused: []string{"solo/product_test.go TestProduct_Own"},
		},
		{
			name:    "a test file that names a product test and doesn't parse",
			files:   map[string]string{"solo/product_test.go": productTest + "}\n"},
			refused: []string{ProductOrderPath, "can't be told", "solo/product_test.go"},
		},
		{
			name: "a product test's name in a string and on a method",
			files: map[string]string{
				"solo/product_test.go": "package solo\n\ntype held struct{}\n\n" +
					"func (held) TestProduct_Own() string {\n\treturn \"func TestProduct_Own(\"\n}\n",
			},
		},
		{
			name:  "a product test under testdata",
			files: map[string]string{"solo/testdata/product_test.go": productTest},
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			repository := wholeKeyRepository(test)
			if len(row.files) > 0 {
				repository.Commit(row.files)
			}
			keyer, openError := Open(repository.Root, closure.RunCommand, row.policy)
			if len(row.refused) == 0 {
				if openError != nil {
					test.Errorf("Open refused %v, want the tree keyed", openError)
				}
				return
			}
			if openError == nil {
				test.Fatalf("Open opened %v, want an error saying %q", keyer, row.refused)
			}
			for _, part := range row.refused {
				if !strings.Contains(openError.Error(), part) {
					test.Errorf("Open refused %q, which doesn't say %q", openError, part)
				}
			}
		})
	}
}
