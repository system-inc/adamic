package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/internal/fresh"
)

// recordSlotNote is a seed whose written value may be a record, or a seeded captured cell that may hold
// one: the write that may close a cycle through it (nil for a cell), the cell's local, and the record
// types it can put on the cycle, a nil one a record type the checker didn't name.
type recordSlotNote struct {
	write   *fresh.Write
	local   int
	records []*checker.Type
}

// graphRecordSite is one record literal: where, the record type it's built as, and whether it's empty, {}
// with no entry and no spread, which holds nothing when it's made.
type graphRecordSite struct {
	node   *ast.Node
	record *checker.Type
	empty  bool
}
