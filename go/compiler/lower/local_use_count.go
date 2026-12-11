package lower

import (
	"reflect"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// localUseCount counts how lowered nodes name a local: its reads, its writes and any other naming,
// by every int field localFields classifies. It looks into the plain structs a node holds (a ForOf's
// Binding) and leaves the statements and expressions a node holds to walk, which visits each on its
// own. A ForOf with a pattern leaves Local unused, a Block's Closes is one more than the local it
// names, and a Try's CatchLocal is -1 when the catch binds nothing.
type localUseCount struct {
	reads, writes, named int
}

func (count *localUseCount) node(node any, local int) {
	value := reflect.ValueOf(node)
	if value.Kind() != reflect.Struct {
		return
	}
	pattern := false
	if loop, isForOf := node.(ir.ForOf); isForOf {
		pattern = len(loop.Pattern) != 0
	}
	count.fields(value, local, pattern)
}

func (count *localUseCount) fields(value reflect.Value, local int, pattern bool) {
	typeName := value.Type().Name()
	for index := 0; index < value.NumField(); index++ {
		field := value.Field(index)
		name := value.Type().Field(index).Name
		role := localFields[typeName+"."+name].role
		switch {
		case field.Type() == reflect.TypeOf(0):
			if typeName == "ForOf" && name == "Local" && pattern {
				continue
			}
			named := local
			if typeName == "Block" && name == "Closes" {
				named = local + 1
			}
			if int(field.Int()) == named {
				count.add(role)
			}
		case field.Type() == reflect.TypeOf([]int(nil)):
			for element := 0; element < field.Len(); element++ {
				if int(field.Index(element).Int()) == local {
					count.add(role)
				}
			}
		case field.Kind() == reflect.Struct && !irNode(field.Type()):
			count.fields(field, local, false)
		case field.Kind() == reflect.Slice &&
			field.Type().Elem().Kind() == reflect.Struct &&
			!irNode(field.Type().Elem()):
			for element := 0; element < field.Len(); element++ {
				count.fields(field.Index(element), local, false)
			}
		}
	}
}

func (count *localUseCount) add(role localRole) {
	switch role {
	case localRead:
		count.reads++
	case localWrite:
		count.writes++
	case localNamed:
		count.named++
	}
}
