package recipe_reads

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/product_recipes"
)

// listOf is recipes.json holding rows, as the house writes it.
func listOf(test *testing.T, rows []product_recipes.CoveredRecipe) string {
	test.Helper()
	var written bytes.Buffer
	encoder := json.NewEncoder(&written)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "    ")
	if encodeError := encoder.Encode(rows); encodeError != nil {
		test.Fatal(encodeError)
	}
	return written.String()
}

// pastedAsTold is list with what pasted says done to it by hand: only what its words say, knowing nothing else.
func pastedAsTold(test *testing.T, list string, row product_recipes.CoveredRecipe, pasted pasting) string {
	test.Helper()
	// endOf is the place right after the row of recipe's closing brace.
	endOf := func(package_ string, function string) int {
		at := strings.Index(list, fmt.Sprintf("\"package\": %q,\n        \"function\": %q,", package_, function))
		if at < 0 {
			test.Fatalf("the list has no row of %s %s", package_, function)
		}
		return at + strings.Index(list[at:], "}") + 1
	}
	if after, isAfter := strings.CutPrefix(pasted.where, afterARow); isAfter {
		after, _, _ = strings.Cut(after, ",")
		package_, function, _ := strings.Cut(after, " ")
		at := endOf(package_, function)
		return list[:at] + pasted.text + list[at:]
	}
	switch pasted.where {
	case firstOfAll:
		at := strings.Index(list, "[") + 1
		return list[:at] + "\n" + pasted.text + list[at:]
	case overItsLines:
		end := endOf(row.Package, row.Function)
		function := fmt.Sprintf("\"function\": %q,\n", row.Function)
		start := strings.LastIndex(list[:end], function) + len(function)
		return list[:start] + pasted.text + "\n    " + list[end-1:]
	}
	test.Fatalf("the place %q is none of those a hand can follow", pasted.where)
	return ""
}

// A row pasted as its answer tells leaves recipes.json whole, in order and as the house writes it, wherever it lands: a
// new one before, between and after the others and alone, an edited one that is first, last or only, and one whose
// reason becomes a run. Several pasted in turn do too, since each finds its place with those before it pasted. Mutants:
// a new row with no comma of its own; each place found among the rows as they were before any was pasted.
func TestARowPastedAsToldLeavesTheListWhole(test *testing.T) {
	test.Parallel()
	recipe := func(package_ string, function string, digest string) product_recipes.Recipe {
		return product_recipes.Recipe{Package: package_, Function: function, Digest: digest}
	}
	held := []product_recipes.CoveredRecipe{
		{Recipe: recipe("go/b", "first", "1"), Run: "J-1111111"},
		{Recipe: recipe("go/b", "second", "2"), Unrun: "It only finds <what> lib builds."},
		{Recipe: recipe("go/d", "third", "3"), Run: "J-3333333", Note: "Built over a planted program."},
	}
	run := func(package_ string, function string) product_recipes.CoveredRecipe {
		return product_recipes.CoveredRecipe{Recipe: recipe(package_, function, "new"), Run: "J-9999999"}
	}
	for _, row := range []struct {
		name string
		held []product_recipes.CoveredRecipe
		rows []product_recipes.CoveredRecipe
	}{
		{"new, before every row", held, []product_recipes.CoveredRecipe{run("go/a", "new")}},
		{"new, between two", held, []product_recipes.CoveredRecipe{run("go/c", "new")}},
		{"new, after every row", held, []product_recipes.CoveredRecipe{run("go/e", "new")}},
		{"new, alone", nil, []product_recipes.CoveredRecipe{run("go/a", "new")}},
		{"edited, first", held, []product_recipes.CoveredRecipe{run("go/b", "first")}},
		{"edited, its reason now a run", held, []product_recipes.CoveredRecipe{run("go/b", "second")}},
		{"edited, last, its note gone", held, []product_recipes.CoveredRecipe{run("go/d", "third")}},
		{"edited, alone", held[:1], []product_recipes.CoveredRecipe{run("go/b", "first")}},
		{"several in turn", held, []product_recipes.CoveredRecipe{
			run("go/a", "one"), run("go/a", "two"), run("go/b", "first"), run("go/e", "one"), run("go/e", "two"),
		}},
	} {
		rows := slices.Clone(row.held)
		if rows == nil {
			rows = []product_recipes.CoveredRecipe{}
		}
		list := listOf(test, rows)
		for _, each := range row.rows {
			pasted, pastingError := pastingOf(each, rows)
			if pastingError != nil {
				test.Fatal(pastingError)
			}
			list = pastedAsTold(test, list, each, pasted)
			rows = withRow(rows, each)
			var read []product_recipes.CoveredRecipe
			if decodeError := json.Unmarshal([]byte(list), &read); decodeError != nil {
				test.Fatalf("%s: pasted as told (%q), the list isn't JSON: %v\n%s", row.name, pasted.where, decodeError,
					list)
			}
			if !slices.Equal(read, rows) {
				test.Errorf("%s: pasted as told (%q), the list holds %+v, want %+v", row.name, pasted.where, read, rows)
			}
		}
		if want := listOf(test, rows); len(row.held) > 0 && list != want {
			test.Errorf("%s: pasted as told, the list is\n%s\nwant it as the house writes it\n%s", row.name, list, want)
		}
	}
}
