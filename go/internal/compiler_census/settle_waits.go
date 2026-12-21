package compiler_census

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// ProductOrderPath is the tree's product order: which product tests each product test waits on, as the settle runs
// them (go/setup/sandboxed-job.sh's sandboxed_products) and Loom's lay kit and build-tree read them.
const ProductOrderPath = "go/command/steward/policy/product-order.json"

// waitShape is a wait's spelling, `<package directory> TestProduct_<name>`, as the settle holds every wait to before
// it runs one.
var waitShape = regexp.MustCompile(
	`^[A-Za-z0-9_][A-Za-z0-9_.-]*(/[A-Za-z0-9_][A-Za-z0-9_.-]*)* TestProduct_[A-Za-z0-9_]*$`,
)

// SettleWaits are the product order's waits by the product test that waits, each spelled as waitShape says. A tree
// without the file has none. A wait spelled otherwise refuses, as the settle refuses it, so a misspelled wait never
// reads as one fewer.
func SettleWaits(root string) (map[string][]string, error) {
	content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(ProductOrderPath)))
	if errors.Is(readError, os.ErrNotExist) {
		return map[string][]string{}, nil
	}
	if readError != nil {
		return nil, readError
	}
	var order struct {
		Waits map[string][]string `json:"waits"`
	}
	if decodeError := json.NewDecoder(bytes.NewReader(content)).Decode(&order); decodeError != nil {
		return nil, fmt.Errorf("%s: %w", ProductOrderPath, decodeError)
	}
	for _, test := range slices.Sorted(maps.Keys(order.Waits)) {
		for _, wait := range append([]string{test}, order.Waits[test]...) {
			if !waitShape.MatchString(wait) {
				return nil, fmt.Errorf("%s: %q isn't `<package> TestProduct_<name>`", ProductOrderPath, wait)
			}
		}
	}
	return order.Waits, nil
}

// settleReach is every package directory outside settled that a settle of settled waits on: the settle runs every
// product test of settled's packages, and each product test it waits on, however far, so a wait out of settled brings
// that test and whatever it waits on in turn. A product test that waits on nothing reaches nothing, so the waits' own
// keys are every test the walk needs: no package's tests are listed. A wait into a directory that is no package
// (packages) is one the settle drops, and reaches nothing.
func settleReach(waits map[string][]string, settled map[string]bool, packages map[string]bool) map[string]bool {
	var reaching []string
	seen := map[string]bool{}
	for _, test := range slices.Sorted(maps.Keys(waits)) {
		if settled[testPackage(test)] {
			reaching = append(reaching, test)
			seen[test] = true
		}
	}
	reached := map[string]bool{}
	for len(reaching) > 0 {
		test := reaching[len(reaching)-1]
		reaching = reaching[:len(reaching)-1]
		for _, wait := range waits[test] {
			directory := testPackage(wait)
			if !packages[directory] {
				continue
			}
			if !settled[directory] {
				reached[directory] = true
			}
			if !seen[wait] {
				seen[wait] = true
				reaching = append(reaching, wait)
			}
		}
	}
	return reached
}

// testPackage is a product test's package directory, the first word of `<package> TestProduct_<name>`.
func testPackage(test string) string {
	directory, _, _ := strings.Cut(test, " ")
	return directory
}

// withSettleWaits adds to each package of dependencies the packages its settle waits on (settleReach), from the
// package and the directories it already depends on, until no settle reaches further: a package a wait adds settles its
// own product tests, whose waits can reach another. A package none of whose product tests waits outside it gains
// nothing, and one with no entry gains one when its own product tests wait elsewhere. The added directories follow the
// ones the census and the declarations gave, sorted.
func withSettleWaits(
	dependencies map[string][]string,
	waits map[string][]string,
	packages map[string]bool,
) map[string][]string {
	units := map[string]bool{}
	for directory := range dependencies {
		units[directory] = true
	}
	for test := range waits {
		if packages[testPackage(test)] {
			units[testPackage(test)] = true
		}
	}
	derived := map[string][]string{}
	for _, unit := range slices.Sorted(maps.Keys(units)) {
		listed := slices.Clone(dependencies[unit])
		settled := map[string]bool{unit: true}
		for _, directory := range listed {
			settled[directory] = true
		}
		var added []string
		for {
			reached := settleReach(waits, settled, packages)
			if len(reached) == 0 {
				break
			}
			for directory := range reached {
				settled[directory] = true
				added = append(added, directory)
			}
		}
		slices.Sort(added)
		if len(listed) > 0 || len(added) > 0 {
			derived[unit] = append(listed, added...)
		}
	}
	return derived
}
