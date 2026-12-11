package lower

import (
	"slices"
	"strings"
	"sync/atomic"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/load"
)

// walkAccessorNames' answer, accessorNames, is the modules' syntax alone: it reads each getter's name through
// memberKeyText, asks no checker, reads no field of the lowering, and replaces accessorNames whole, so nothing a
// lowering holds before it changes what it leaves. The latent census makes a fresh lowering for each of its
// units, and each walked every module of the program again before it lowered: 60 s of the tsc entry census's CPU,
// where production walks once a lowering (#hjspb3b). So a census run hands its lowerings one accessorNamesCache,
// as it does an inheritanceCache (inheritance_cache.go), and a lowering takes a copy of the answer the first
// lowering over its program walked. The cache is its own file, not inheritance_cache.go's, because its key is
// another: the program alone, where inheritance's holds the checker it asked (#hjspb3b).

// accessorNamesCache is walkAccessorNames' answer for each program a run's lowerings walked. Production makes
// none and walks; the latent census makes one a run (lower.go.txt's latentRun), which state_copy shares. A run
// lowers one unit at a time, so it takes no lock (#hjspb3b).
type accessorNamesCache struct {
	answers map[accessorNamesKey]accessorNamesAnswer
}

// accessorNamesKey is what the answer is a function of, beside the modules the answer holds: the program, and
// no checker, since the walk asks none, so a run's lowerings take one answer across every file's checker where a
// checker in the key would walk once a file. The program holds its modules itself, so the key keeps nothing
// alive the program doesn't (#hjspb3b).
type accessorNamesKey struct {
	program *load.Program
}

// accessorNamesAnswer is one walk's accessorNames, which no lowering holds: each takes a clone of it (#hjspb3b).
type accessorNamesAnswer struct {
	// modules is what the walk read. A census run hands every unit the same modules; an ask with others walks
	// (#hjspb3b).
	modules       []*ast.SourceFile
	accessorNames map[string]bool
}

// accessorNamesWalks, when a test sets it, counts the walks walkAccessorNames makes, so a pin holds a run's
// lowerings to one walk per program. It's nil outside those tests (#hjspb3b).
var accessorNamesWalks atomic.Pointer[atomic.Int64]

// accessorNamesCompare, set only by tests, walks the program again beside every answer taken from the cache and
// panics where the two differ (accessorNamesCompared). Tests that set it aren't parallel, and no parallel test
// runs beside a sequential one (#hjspb3b).
var accessorNamesCompare atomic.Bool

// accessorNamesOnly is every name one map holds that the other lacks or holds with another value, sorted
// (#hjspb3b).
func accessorNamesOnly(one, other map[string]bool) string {
	names := []string{}
	for name, getter := range one {
		if held, found := other[name]; !found || held != getter {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return "[" + strings.Join(names, " ") + "]"
}
