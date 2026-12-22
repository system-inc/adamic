package recipe_reads

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/product_recipes"
)

// A pasting is a row as recipes.json takes it: where it goes, in words, and the text to paste there, so that pasted as
// told it leaves the list whole, wherever the row lands. An edited recipe's row keeps its braces and what is around
// them, and a new one brings the comma its place needs.
type pasting struct {
	where string
	text  string
}

const (
	overItsLines = "In its row, put these lines in place of all those under \"function\":"
	afterARow    = "Paste this right after the closing } of the row of "
	firstOfAll   = "Paste this right after the opening [, before every row:"
)

// pastingOf is where row goes among rows, which are in order by package and function, and the text to paste there.
func pastingOf(row product_recipes.CoveredRecipe, rows []product_recipes.CoveredRecipe) (pasting, error) {
	// Written without json's escapes for HTML, as recipes.json is.
	var written bytes.Buffer
	encoder := json.NewEncoder(&written)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("    ", "    ")
	if encodeError := encoder.Encode(row); encodeError != nil {
		return pasting{}, encodeError
	}
	text := "    " + strings.TrimSpace(written.String())
	at, isThere := placeIn(row, rows)
	switch {
	case isThere:
		// The lines of a row are its brace, its package, its function, what stands on them, and its brace.
		lines := strings.Split(text, "\n")
		return pasting{overItsLines, strings.Join(lines[3:len(lines)-1], "\n")}, nil
	case at > 0:
		return pasting{afterARow + called(rows[at-1].Recipe) + ", before the comma if it has one:", ",\n" + text}, nil
	case len(rows) > 0:
		return pasting{firstOfAll, text + ","}, nil
	}
	return pasting{firstOfAll, text}, nil
}

// placeIn is where row's recipe is among rows, or where a row of its own goes.
func placeIn(row product_recipes.CoveredRecipe, rows []product_recipes.CoveredRecipe) (int, bool) {
	return slices.BinarySearchFunc(rows, row, func(
		one product_recipes.CoveredRecipe,
		other product_recipes.CoveredRecipe,
	) int {
		if one.Package != other.Package {
			return strings.Compare(one.Package, other.Package)
		}
		return strings.Compare(one.Function, other.Function)
	})
}

// withRow is rows with row in its place, as they are once it's pasted.
func withRow(rows []product_recipes.CoveredRecipe, row product_recipes.CoveredRecipe) []product_recipes.CoveredRecipe {
	at, isThere := placeIn(row, rows)
	if isThere {
		changed := slices.Clone(rows)
		changed[at] = row
		return changed
	}
	return slices.Insert(slices.Clone(rows), at, row)
}

// called is recipe as every answer names it.
func called(recipe product_recipes.Recipe) string {
	return recipe.Package + " " + recipe.Function
}
