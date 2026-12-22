package unit_key

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"os"
	"slices"
	"strings"
)

// ProductOrderPath is the tree's product order: which product tests each product test waits on, as the settle runs
// them (go/setup/sandboxed-job.sh's sandboxed_products).
const ProductOrderPath = "go/command/steward/policy/product-order.json"

// waitShape is a wait's spelling, `<package directory> TestProduct_<name>`, the shape the settle holds a wait to.
var waitShape = regexp.MustCompile(
	`^[A-Za-z0-9_][A-Za-z0-9_.-]*(/[A-Za-z0-9_][A-Za-z0-9_.-]*)* TestProduct_[A-Za-z0-9_]*$`,
)

// settleWaits are a product order's waits by the product test that waits. A file that is empty or nil holds none. One
// that isn't the order's JSON, or names a test or a wait spelled other than waitShape, refuses, as the settle refuses
// a wait it can't read, so a misspelled wait never reads as one fewer.
func settleWaits(name string, content []byte) (map[string][]string, error) {
	if len(content) == 0 {
		return map[string][]string{}, nil
	}
	var order struct {
		Waits map[string][]string `json:"waits"`
	}
	if decodeError := json.NewDecoder(bytes.NewReader(content)).Decode(&order); decodeError != nil {
		return nil, fmt.Errorf("%s isn't the product order's JSON: %w", name, decodeError)
	}
	for _, test := range slices.Sorted(maps.Keys(order.Waits)) {
		for _, wait := range append([]string{test}, order.Waits[test]...) {
			if !waitShape.MatchString(wait) {
				return nil, fmt.Errorf("%s: %q isn't `<package> TestProduct_<name>`", name, wait)
			}
		}
	}
	if order.Waits == nil {
		return map[string][]string{}, nil
	}
	return order.Waits, nil
}

// settledPackages are the package directories a unit's settle waits on beyond its own and its compilers', sorted: the
// settle runs every product test of the unit's package and of each compiler the map lists for it, then each product
// test one of those waits on, however far, so a wait out of the settled packages brings that one test in and whatever
// it waits on in turn, never the rest of its package's. The unit reads what those product tests build, so its key
// holds the package of each as it holds a compiler, whole (go/tests/oracle, whose runtime archives the compilers' own
// product tests wait on): the over-key of a package for the product tests of it the unit reaches.
// The walk follows the product order alone, never a list typed by hand: a product test that waits on nothing reaches
// nothing, and a wait into a directory that is no package of the tree (packages) is one the settle drops.
func settledPackages(
	waits map[string][]string,
	directory string,
	compilers []string,
	packages map[string]bool,
) []string {
	settled := map[string]bool{directory: true}
	for _, compiler := range compilers {
		settled[compiler] = true
	}
	var reaching []string
	seen := map[string]bool{}
	for _, test := range slices.Sorted(maps.Keys(waits)) {
		if settled[waitPackage(test)] {
			reaching = append(reaching, test)
			seen[test] = true
		}
	}
	var added []string
	for len(reaching) > 0 {
		test := reaching[len(reaching)-1]
		reaching = reaching[:len(reaching)-1]
		for _, wait := range waits[test] {
			waited := waitPackage(wait)
			if !packages[waited] {
				continue
			}
			if !settled[waited] {
				settled[waited] = true
				added = append(added, waited)
			}
			if !seen[wait] {
				seen[wait] = true
				reaching = append(reaching, wait)
			}
		}
	}
	if os.Getenv("MEASURE_NO_SETTLED") != "" {
		return nil
	}
	slices.Sort(added)
	return added
}

// waitPackage is a product test's package directory, the first word of `<package> TestProduct_<name>`.
func waitPackage(test string) string {
	directory, _, _ := strings.Cut(test, " ")
	return directory
}
