package native

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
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

// heldRead is one field read as a union: the field's name as a C expression, the names it can be (more than one for a
// computed key), and the site its stop names. The object and the slot it loads are in the C, inside the read's mark.
type heldRead struct {
	name  string
	names []string
	where string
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
// expression and names what it can be. where is the read's site, file:line:column. The object and the slot are written
// inside the mark, so a later pass over the C that renames a local (emitter_outline.go) renames it there too. A mark
// is \x01 index \x02 object \x03 slot \x04, bytes no literal holds (cLiteral escapes them).
func (nativeEmitter *emitter) holdBoxed(object, slot, name string, names []string, where string) string {
	index := nativeEmitter.heldIndex(heldRead{name, names, where})
	return fmt.Sprintf("\x01%d\x02%s\x03%s\x04", index, object, slot)
}

// heldIndex is the number a mark says for read, one for all that settle the same. Instances of one body share a
// symbol and have to stay one body, so a mark says nothing about when it was written.
func (nativeEmitter *emitter) heldIndex(read heldRead) int {
	// A helper the compiler made serves every place that calls it, and one symbol stands for all that read alike
	// (finishAccessors makes a dispatcher for each site), so its guard names no site.
	if nativeEmitter.helperBody {
		read.where = ""
	}
	key := fmt.Sprintf("%q %q %q", read.name, read.names, read.where)
	index, found := nativeEmitter.heldIndexes[key]
	if !found {
		index = len(nativeEmitter.heldReads)
		nativeEmitter.heldReads = append(nativeEmitter.heldReads, read)
		if nativeEmitter.heldIndexes == nil {
			nativeEmitter.heldIndexes = map[string]int{}
		}
		nativeEmitter.heldIndexes[key] = index
	}
	return index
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
	return nativeEmitter.settleMarks(source, shared)
}

// slotsAlone is source with every mark read as its slot alone.
func (nativeEmitter *emitter) slotsAlone(source string) string {
	unguarded := nativeEmitter.unguardedFieldReads
	nativeEmitter.unguardedFieldReads = true
	defer func() { nativeEmitter.unguardedFieldReads = unguarded }()
	return nativeEmitter.settleMarks(source, nil)
}

// settleMarks replaces each held read's mark with the C it becomes: the guard, where a shape may hold one of its
// names bare, and otherwise the slot alone. A mark inside another closes first, so it's written first.
func (nativeEmitter *emitter) settleMarks(source string, shared map[string]bool) string {
	type mark struct {
		index, split int
		text         strings.Builder
	}
	open := []*mark{{}}
	for position := 0; position < len(source); {
		next := strings.IndexAny(source[position:], "\x01\x03\x04")
		if next < 0 {
			open[len(open)-1].text.WriteString(source[position:])
			break
		}
		open[len(open)-1].text.WriteString(source[position : position+next])
		position += next
		top := open[len(open)-1]
		switch source[position] {
		case '\x01':
			digits, _, found := strings.Cut(source[position+1:], "\x02")
			index, parseError := strconv.Atoi(digits)
			if !found || parseError != nil {
				// Invariant: holdBoxed alone writes \x01, always with its index and \x02, and cLiteral escapes both.
				panic("native: compiler bug: a held read's mark has no index")
			}
			open = append(open, &mark{index: index})
			position += len(digits) + 2
		case '\x03':
			top.split = top.text.Len()
			position++
		default:
			open = open[:len(open)-1]
			text := top.text.String()
			read := nativeEmitter.heldReads[top.index]
			open[len(open)-1].text.WriteString(nativeEmitter.settled(read, shared, text[:top.split], text[top.split:]))
			position++
		}
	}
	if len(open) != 1 {
		// Invariant: holdBoxed writes a mark whole, and nothing cuts an expression apart.
		panic("native: compiler bug: a held read's mark reached the C unclosed")
	}
	return open[0].text.String()
}

// settled is the C one held read becomes.
func (nativeEmitter *emitter) settled(read heldRead, shared map[string]bool, object, slot string) string {
	if nativeEmitter.unguardedFieldReads ||
		len(read.names) > 0 && !slices.ContainsFunc(read.names, func(name string) bool { return shared[name] }) {
		return slot
	}
	before := ir.FieldHeldBareStop
	if read.where != "" {
		before = nativeEmitter.fromEntry(read.where) + ": " + before
	}
	return fmt.Sprintf("adamic_field_held_boxed(%s, %s, %s, %s)", object, slot, read.name, cString(before))
}
