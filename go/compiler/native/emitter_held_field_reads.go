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

// heldRead is one field read as a union, or one field written (emitter_held_field_writes.go): the field's name as a C
// expression, the names it can be (more than one for a computed key), and the site its stop names. wants is the slot
// kind a write stores, and empty for a read. orBoolean is a write of a boolean | undefined, which fits a boolean's
// slot as well. The object and the slot are in the C, inside the access's mark.
type heldRead struct {
	name      string
	names     []string
	where     string
	wants     string
	orBoolean bool
}

// The kinds a shape may hold a field as, one bit each (adamic.h's adamic_field_kind).
const (
	heldNumber uint8 = 1 << iota
	heldBoolean
	heldReference
)

// heldKindBits is the bit of each slot kind, by its name in C (fieldStorageKind).
var heldKindBits = map[string]uint8{
	"adamic_field_number":    heldNumber,
	"adamic_field_boolean":   heldBoolean,
	"adamic_field_reference": heldReference,
}

// runtimeHeldFieldKinds are the fields the runtime's own shapes hold, a Stats', a match's, an iterator's result and
// the rest, each with the kinds it's held as. TestRuntimeHeldFieldKindsAreListed reads them out of the runtime.
var runtimeHeldFieldKinds = map[string]uint8{
	"#compare": heldReference, "#compiler": heldReference, "#identity": heldNumber, "#locale": heldReference,
	"#message": heldReference, "#time": heldNumber, "0": heldNumber | heldBoolean | heldReference,
	"1": heldNumber | heldBoolean | heldReference, "__program": heldNumber, "atime": heldReference,
	"atimeMs": heldNumber, "birthtime": heldReference, "birthtimeMs": heldNumber, "blksize": heldNumber,
	"blocks": heldNumber, "body": heldReference, "bytes": heldReference, "clearMarks": heldReference,
	"clearMeasures": heldReference, "close": heldReference, "code": heldReference, "ctime": heldReference,
	"ctimeMs": heldNumber, "dev": heldNumber, "done": heldBoolean, "dotAll": heldBoolean,
	"duration": heldNumber, "entryType": heldReference, "errno": heldNumber, "filename": heldReference,
	"finalized": heldNumber, "flags": heldReference, "gid": heldNumber, "global": heldBoolean,
	"groups": heldReference, "hasIndices": heldBoolean, "heapUsed": heldNumber, "ignoreCase": heldBoolean,
	"index": heldNumber, "indices": heldReference, "ino": heldNumber, "input": heldReference,
	"iterator": heldReference, "key": heldNumber, "kind": heldReference, "lastIndex": heldNumber,
	"mark": heldReference, "measure": heldReference, "message": heldReference, "mode": heldNumber,
	"mtime": heldReference, "mtimeMs": heldNumber, "multiline": heldBoolean, "name": heldReference,
	"names": heldReference, "next": heldReference, "nlink": heldNumber, "nodeKind": heldNumber,
	"now": heldReference, "offset": heldNumber, "on": heldReference, "part": heldNumber, "path": heldReference,
	"planned": heldBoolean, "rdev": heldNumber, "regex": heldReference, "set": heldBoolean,
	"setBlocking": heldReference, "size": heldNumber, "source": heldReference, "startTime": heldNumber,
	"status": heldNumber, "sticky": heldBoolean, "string": heldReference, "symbolName": heldReference,
	"symbolicLink": heldBoolean, "syscall": heldReference, "text": heldReference, "timeOrigin": heldNumber,
	"type": heldNumber | heldReference, "uid": heldNumber, "unicode": heldBoolean, "unicodeSets": heldBoolean,
	"value": heldNumber | heldBoolean | heldReference,
}

// holdBoxed is slot, a field of object read as a union, marked for settleHeldReads. name is the field's name as a C
// expression and names what it can be. where is the read's site, file:line:column. The object and the slot are written
// inside the mark, so a later pass over the C that renames a local (emitter_outline.go) renames it there too. A mark
// is \x01 index \x02 object \x03 slot \x04, bytes no literal holds (cLiteral escapes them).
func (nativeEmitter *emitter) holdBoxed(object, slot, name string, names []string, where string) string {
	index := nativeEmitter.heldIndex(heldRead{name: name, names: names, where: where})
	return fmt.Sprintf("\x01%d\x02%s\x03%s\x04", index, object, slot)
}

// heldIndex is the number a mark says for read, one for all that settle the same. Instances of one body share a
// symbol and have to stay one body, so a mark says nothing about when it was written.
func (nativeEmitter *emitter) heldIndex(read heldRead) int {
	// One symbol stands for copies made for different places (a getter's dispatcher for each read by key), so their
	// guards name none of them.
	if nativeEmitter.sharedBody {
		read.where = ""
	}
	key := fmt.Sprintf("%q %q %q %q %t", read.name, read.names, read.where, read.wants, read.orBoolean)
		read.where = ""
	}
	key := fmt.Sprintf("%q %q %q %q %t", read.name, read.names, read.where, read.wants, read.orBoolean)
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

// noteHeldFields records how a declared shape holds each of its names.
func (nativeEmitter *emitter) noteHeldFields(names []string, types []ir.Type) {
	if nativeEmitter.heldKinds == nil {
		nativeEmitter.heldKinds = map[string]uint8{}
	}
	for index, name := range names {
		nativeEmitter.heldKinds[name] |= heldKindBits[fieldStorageKind(types[index])]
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

// settleHeldReads is the program's C with each marked access written: behind the guard where some shape could hold
// the name another way, and as the slot alone otherwise.
func (nativeEmitter *emitter) settleHeldReads(source string) string {
	if len(nativeEmitter.heldReads) == 0 {
		return source
	}
	return nativeEmitter.settleMarks(source, nativeEmitter.everyHeldKind())
}

// everyHeldKind is how any object of the program may hold each name: the declared shapes', the runtime's own, a
// decoded JSON object's and a spread copy's replaced fields.
func (nativeEmitter *emitter) everyHeldKind() map[string]uint8 {
	held := map[string]uint8{}
	for name, kinds := range runtimeHeldFieldKinds {
		held[name] |= kinds
	}
	for name, kinds := range nativeEmitter.heldKinds {
		held[name] |= kinds
	}
	// Two shapes are built as the program runs: a decoded JSON object's (json_decode.c), from the schema's names,
	// and a spread copy with fields replaced (object_spread.c), whose replaced slots hold what the literal gives.
	walkExpressions(nativeEmitter.program, func(expression ir.Expression) {
		switch made := expression.(type) {
		case ir.JsonDecode:
			for _, node := range made.Schema.Nodes {
				for _, field := range node.Fields {
					held[field.Name] |= heldKindBits[fieldStorageKind(made.Schema.Nodes[field.Node].Of)]
				}
			}
		case ir.ObjectLiteral:
			if made.SpreadWith {
				for _, field := range made.Fields {
					held[field.Name] |= heldKindBits[fieldStorageKind(field.Value.Type())]
				}
			}
		default:
			// Every other expression makes no shape of its own.
		}
	})
	return held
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
func (nativeEmitter *emitter) settleMarks(source string, held map[string]uint8) string {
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
			open[len(open)-1].text.WriteString(nativeEmitter.settled(read, held, text[:top.split], text[top.split:]))
			position++
		}
	}
	if len(open) != 1 {
		// Invariant: holdBoxed writes a mark whole, and nothing cuts an expression apart.
		panic("native: compiler bug: a held read's mark reached the C unclosed")
	}
	return open[0].text.String()
}

// settled is the C one held access becomes. A read follows its slot, so a name any object holds bare is asked; a
// write is asked where any object holds the name as another kind than it stores.
func (nativeEmitter *emitter) settled(read heldRead, held map[string]uint8, object, slot string) string {
	other := heldNumber | heldBoolean
	if read.wants != "" {
		other = (heldNumber | heldBoolean | heldReference) &^ heldKindBits[read.wants]
		if read.orBoolean {
			other &^= heldBoolean
		}
	}
	heldAnotherWay := func(name string) bool { return held[name]&other != 0 }
	if nativeEmitter.unguardedFieldReads || len(read.names) > 0 && !slices.ContainsFunc(read.names, heldAnotherWay) {
		return slot
	}
	before, guard := ir.FieldHeldBareStop, "adamic_field_held_boxed"
	if read.wants != "" {
		before, guard = ir.FieldHeldWrittenStop, "adamic_field_held_written"
	}
	if read.where != "" {
		before = nativeEmitter.fromEntry(read.where) + ": " + before
	}
	if read.wants != "" {
		also := read.wants
		if read.orBoolean {
			also = fieldStorageKind(ir.Boolean)
		}
		words := cString(before)
		return fmt.Sprintf("%s(%s, %s, %s, %s, %s, %s)", guard, object, slot, read.wants, also, read.name, words)
	}
	return fmt.Sprintf("%s(%s, %s, %s, %s)", guard, object, slot, read.name, cString(before))
}
