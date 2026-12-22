package recipe_reads

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// productOrderPath is the settle's order: which product tests each one waits on.
const productOrderPath = "go/command/steward/policy/product-order.json"

// A Wave is the product tests that can run at once, each as `<directory> <test>`.
type Wave []string

// WavesOf are tests and every test they wait on, in waves: each test's waits are all in waves before its own.
func WavesOf(tests []string, waits map[string][]string) ([]Wave, error) {
	level := map[string]int{}
	var levelOf func(test string, above []string) (int, error)
	levelOf = func(test string, above []string) (int, error) {
		if known, isKnown := level[test]; isKnown {
			return known, nil
		}
		if slices.Contains(above, test) {
			return 0, fmt.Errorf("%s waits on itself in %s", test, productOrderPath)
		}
		most := 0
		for _, waited := range waits[test] {
			below, levelError := levelOf(waited, append(slices.Clone(above), test))
			if levelError != nil {
				return 0, levelError
			}
			most = max(most, below+1)
		}
		level[test] = most
		return most, nil
	}
	for _, test := range tests {
		if _, levelError := levelOf(test, nil); levelError != nil {
			return nil, levelError
		}
	}
	var waves []Wave
	for test, at := range level {
		for len(waves) <= at {
			waves = append(waves, nil)
		}
		waves[at] = append(waves[at], test)
	}
	for _, each := range waves {
		slices.Sort(each)
	}
	return waves, nil
}

// ReadWaits are product-order.json's waits under root.
func ReadWaits(root string) (map[string][]string, error) {
	contents, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(productOrderPath)))
	if readError != nil {
		return nil, readError
	}
	var order struct {
		Waits map[string][]string `json:"waits"`
	}
	return order.Waits, json.Unmarshal(contents, &order)
}

// SkipSaid is why the test named name skipped, as output, go test -v's, says it: "" when it didn't, and that it gave no
// reason when it gave none. A test that skips passes, so nothing else tells it from one that built nothing.
func SkipSaid(output string, name string) string {
	before, _, isSkipped := strings.Cut(output, "--- SKIP: "+name+" (")
	if !isSkipped {
		return ""
	}
	// go says a skip's reason on the line before its end, after the place that skipped.
	lines := strings.Split(strings.TrimSpace(before), "\n")
	if _, why, isSaid := strings.Cut(lines[len(lines)-1], ".go:"); isSaid {
		if _, why, _ = strings.Cut(why, ": "); strings.TrimSpace(why) != "" {
			return strings.TrimSpace(why)
		}
	}
	return "it gave no reason"
}

// BuildEnvironment is environment with products as the one build cache its process knows.
func BuildEnvironment(environment []string, products string) []string {
	kept := slices.DeleteFunc(slices.Clone(environment), func(each string) bool {
		return strings.HasPrefix(each, "ADAMIC_BUILD_") || strings.HasPrefix(each, "PWD=")
	})
	return append(kept, "ADAMIC_BUILD_CACHE_DIR="+products)
}
