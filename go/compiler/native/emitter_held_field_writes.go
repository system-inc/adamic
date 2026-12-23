package native

import (
	"fmt"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// A field write stores as the writer's type holds the value. tsc lets an object made through a narrower type, or a
// spread's copy of one, be written through a wider type, and the slot it has is the narrower one: letting go of a bare
// number as a reference frees an address that is none, and a number's bits left in a reference's slot are followed
// later. So the write asks the object's shape how it holds the field (adamic_field_held_written) wherever some shape
// could hold that name another way, marked and settled as a read is (emitter_held_field_reads.go).

// holdWritten is slot, object's field name about to take a value of type stored, marked for settleHeldReads. site is
// the write's ir Site.
func (nativeEmitter *emitter) holdWritten(object, slot, name string, stored ir.Type, site int) string {
	where := ""
	if site > 0 && site <= len(nativeEmitter.program.WriteWheres) {
		where = nativeEmitter.program.WriteWheres[site-1]
	}
	// A boolean | undefined is recorded as a number is, and its byte is a boolean's: nothing is let go, and whoever
	// reads the field this way reads the wider type.
	index := nativeEmitter.heldIndex(heldRead{
		name:      cString(name),
		names:     []string{name},
		where:     where,
		wants:     fieldStorageKind(stored),
		orBoolean: stored == ir.MaybeBoolean,
	})
	return fmt.Sprintf("\x01%d\x02%s\x03%s\x04", index, object, slot)
}
