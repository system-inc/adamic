package recipe_reads

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/product_recipes"
)

// A test can read a file and then hand what it read to a build, which no log can tell from a file it read for itself.
// So a recipe whose test read any before it asked for the build is settled only once its row says why they don't
// matter, or which flag holds them, and names where each is, so a file read later isn't passed by a reason given
// before it.

// shownPlaces is how many places a row's note is begun with: folders are taken a level up until there are no more.
const shownPlaces = 12

// explanationOf is the part of recipe's note among rows that explains what was read before the build, "" when it has
// none or its reason isn't given. An edited recipe keeps its row's, which every answer says again to be read anew.
func explanationOf(recipe product_recipes.Recipe, rows []product_recipes.CoveredRecipe) string {
	at, isThere := placeIn(product_recipes.CoveredRecipe{Recipe: recipe}, rows)
	if !isThere {
		return ""
	}
	_, said, isSaid := strings.Cut(rows[at].Note, product_recipes.ReadBefore)
	_, reason, _ := strings.Cut(said, ": ")
	if !isSaid || strings.TrimSpace(reason) == "" || strings.Contains(reason, product_recipes.ReasonWanted) {
		return ""
	}
	return product_recipes.ReadBefore + said
}

// unexplained are the files explanation doesn't name, by themselves or by a folder above them, in order. A folder at
// the tree's top, such as `go`, names none of them: every later read would be under it, and none asked about again.
func unexplained(files map[string]string, explanation string) []string {
	named, _, _ := strings.Cut(strings.TrimPrefix(explanation, product_recipes.ReadBefore), ": ")
	places := strings.Split(named, ", ")
	return slices.DeleteFunc(slices.Sorted(maps.Keys(files)), func(file string) bool {
		return slices.ContainsFunc(places, func(place string) bool {
			return file == place || strings.Contains(strings.TrimSuffix(place, "/"), "/") && isUnder(file, place)
		})
	})
}

// placesOf are files by themselves, or the folders they are under when there are more than shownPlaces, each deep one
// taken up a level until there are no more than that or none is deeper than two.
func placesOf(files []string) []string {
	places := slices.Sorted(slices.Values(files))
	for len(places) > shownPlaces {
		deepest := 0
		for _, place := range places {
			deepest = max(deepest, strings.Count(place, "/"))
		}
		if deepest < 2 {
			break
		}
		for index, place := range places {
			if strings.Count(place, "/") == deepest {
				places[index] = path.Dir(place)
			}
		}
		slices.Sort(places)
		places = slices.Compact(places)
	}
	return slices.DeleteFunc(slices.Clone(places), func(place string) bool {
		return slices.ContainsFunc(places, func(above string) bool { return above != place && isUnder(place, above) })
	})
}

// isUnder says file is place, or in the folder place.
func isUnder(file string, place string) bool {
	return file == place || strings.HasPrefix(file, strings.TrimSuffix(place, "/")+"/")
}
