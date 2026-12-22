package recipe_reads

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/unit_key/build_floor"
)

// The build floor reads a recipe's code to say which files its product is made from. Where it can't, it has every
// package that reaches the recipe tested again at each merge, and no test is red, so whoever edited the recipe would
// never hear of it. An answer says it, beside a verdict it doesn't change: the recipe declares what it reads.

// A Rerun is what a recipe the floor can't read costs: where it is, a file and its line, and the packages it has
// tested at every merge.
type Rerun struct {
	At       string
	Packages []string
}

// rerunRuledBy is who rules on a recipe the floor can't read.
const rerunRuledBy = "Keys (@system_adamic_loom_planning_keys)"

// RerunsOf are the reruns verdicts, the floor's by each unit's package, lay to a function of the tree, by the function
// as a recipe is named, `<directory>.<function>`: one it keys a unit on the whole tree for, or holds a unit's pass back
// for. A site the baseline shadows costs nothing and is left out.
func RerunsOf(verdicts map[string]build_floor.Verdict) map[string]Rerun {
	reruns := map[string]Rerun{}
	for _, unit := range slices.Sorted(maps.Keys(verdicts)) {
		for _, site := range slices.Concat(verdicts[unit].Wide, verdicts[unit].Held) {
			name := strings.TrimPrefix(site.Package, modulePath) + "." + site.Function
			rerun, isKnown := reruns[name]
			if !isKnown {
				rerun.At = fmt.Sprintf("%s:%d", site.File, site.Line)
			}
			if tested := strings.TrimPrefix(unit, modulePath); !slices.Contains(rerun.Packages, tested) {
				rerun.Packages = append(rerun.Packages, tested)
			}
			reruns[name] = rerun
		}
	}
	return reruns
}

// note is what an answer says of rerun.
func (rerun Rerun) note() string {
	return fmt.Sprintf("  One thing to pass on, which changes nothing above: steward can't read which files it "+
		"lists, at\n  %s, so the tests of %s run at every merge. Ask %s, who rules on it.", rerun.At,
		packagesListed(rerun.Packages), rerunRuledBy)
}

// packagesListed is how many packages there are and the first of them, or the one there is.
func packagesListed(packages []string) string {
	if len(packages) == 1 {
		return packages[0]
	}
	return fmt.Sprintf("%d packages, %s among them,", len(packages), packages[0])
}
