package native

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"sync/atomic"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// unitKeying is everything a build's units are keyed by but each unit's own name and bytes, and the environment they
// compile under, read once a build before any of them compiles: the platform, clang's build (unitClang), the
// environment clang reads, the flags, how a unit is compiled, the resolution table (unitHeaderParts), and every file of
// the directory a unit compiles in, by name and contents.
type unitKeying struct {
	parts []string
	// first is the line every unit begins with, the probe's whole source.
	first       string
	environment []string
	// check, when set, says which hits are compiled again to check them, in place of unitChecked: a test's seam.
	check func(unit compilationUnit) bool
	// mismatched is whether any unit's cold check in this build made other bytes (compileUnits).
	mismatched atomic.Bool
}

// checked says whether unit's hit is compiled again to check it.
func (keying *unitKeying) checked(unit compilationUnit) bool {
	if keying.check != nil {
		return keying.check(unit)
	}
	return unitChecked()
}

// key is unit's key under keying: its parts and the unit by name and contents.
func (keying *unitKeying) key(unit compilationUnit) string {
	return native_runtime.PartsKey(
		append(slices.Clone(keying.parts), fmt.Sprintf("unit %s %x", unit.name, sha256.Sum256([]byte(unit.source)))),
	)
}
