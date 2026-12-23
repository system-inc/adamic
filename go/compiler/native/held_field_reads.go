package native

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// A field read held as a union follows the slot as an address. An object made through a narrower type holds a number or
// a boolean there bare, and tsc lets it be seen through the wider one, so the read asks the object's shape how it holds
// the field (adamic_field_held_boxed) wherever some shape could hold that name bare.
//
// Which names those are is known only once every shape is declared, and reads are written before then. So each such
// read is left as a marker, settled when the program's C is whole: the guard where the name is shared, and the slot
// alone, the C a read without any of this writes, where it isn't. The names are the declared shapes' own and never a
// list of the places that let a wider view through.

// heldRead is one field read as a union: the object and the slot it loads, as C expressions, the field's name as a C
// string, the names it can be (more than one for a computed key), and the site its stop names.
type heldRead struct {
	object, slot, name string
	names              []string
	where              string
}

// runtimeBareFieldNames are the fields the runtime's own shapes hold bare: a Stats', a match's, an iterator's result
// and the rest. TestRuntimeBareFieldNamesAreListed reads them out of the runtime's sources.
var runtimeBareFieldNames = []string{
	"#identity", "#time", "0", "1", "__program", "atimeMs", "birthtimeMs", "blksize", "blocks",
	"ctimeMs", "dev", "done", "dotAll", "duration", "errno", "finalized", "gid", "global", "hasIndices", "heapUsed",
	"ignoreCase", "index", "ino", "key", "lastIndex", "mode", "mtimeMs", "multiline", "nlink", "nodeKind", "offset",
	"part", "planned", "rdev", "set", "size", "startTime", "status", "sticky", "symbolicLink", "timeOrigin", "type",
	"uid", "unicode", "unicodeSets", "value",
}

// holdBoxed is slot, a field of object read as a union, marked for settleHeldReads. name is the field's name as a C
// expression and names what it can be. where is the read's site, file:line:column.
func (nativeEmitter *emitter) holdBoxed(object, slot, name string, names []string, where string) string {
	nativeEmitter.heldReads = append(nativeEmitter.heldReads, heldRead{object, slot, name, names, where})
	return fmt.Sprintf("\x01%d\x02", len(nativeEmitter.heldReads)-1)
}

// noteBareFields records the names a declared shape holds bare, each a number or a boolean or either beside undefined.
func (nativeEmitter *emitter) noteBareFields(names []string, types []ir.Type) {
	for index, name := range names {
		if !types[index].IsReference() {
			if nativeEmitter.bareFields == nil {
				nativeEmitter.bareFields = map[string]bool{}
			}
			nativeEmitter.bareFields[name] = true
		}
	}
}

// fromEntry is a site, file:line:column, with its file named from the entry's directory (Adamic.md, names-site):
// never a machine's path.
func (nativeEmitter *emitter) fromEntry(where string) string {
	column := strings.LastIndexByte(where, ':')
	if column < 0 {
		return where
	}
	line := strings.LastIndexByte(where[:column], ':')
	if line < 0 {
		return where
	}
	file, relativeError := filepath.Rel(nativeEmitter.program.SourceDirectory, where[:line])
	if relativeError != nil {
		// Ignored: a file that can't be named from the entry's directory is named by its own name alone.
		file = filepath.Base(where[:line])
	}
	return filepath.ToSlash(file) + where[line:]
}

// settleHeldReads is the program's C with each marked read written: behind the guard where some shape could hold the
// name bare, and as the slot alone otherwise.
func (nativeEmitter *emitter) settleHeldReads(source string) string {
	if len(nativeEmitter.heldReads) == 0 {
		return source
	}
	shared := map[string]bool{}
	for _, name := range runtimeBareFieldNames {
		shared[name] = true
	}
	for name := range nativeEmitter.bareFields {
		shared[name] = true
	}
	// A decoded JSON object's shape is built as it runs (json_decode.c), from the schema's names.
	walkExpressions(nativeEmitter.program, func(expression ir.Expression) {
		decode, ok := expression.(ir.JsonDecode)
		if !ok {
			return
		}
		for _, node := range decode.Schema.Nodes {
			for _, field := range node.Fields {
				if !decode.Schema.Nodes[field.Node].Of.IsReference() {
					shared[field.Name] = true
				}
			}
		}
	})
	replacements := make([]string, 0, 2*len(nativeEmitter.heldReads))
	for index, read := range nativeEmitter.heldReads {
		written := read.slot
		if !nativeEmitter.unguardedFieldReads && (len(read.names) == 0 ||
			slices.ContainsFunc(read.names, func(name string) bool { return shared[name] })) {
			before := ir.FieldHeldBareStop
			if read.where != "" {
				before = nativeEmitter.fromEntry(read.where) + ": " + before
			}
			written = fmt.Sprintf(
				"adamic_field_held_boxed(%s, %s, %s, %s)",
				read.object,
				read.slot,
				read.name,
				cString(before),
			)
		}
		replacements = append(replacements, fmt.Sprintf("\x01%d\x02", index), written)
	}
	return strings.NewReplacer(replacements...).Replace(source)
}
