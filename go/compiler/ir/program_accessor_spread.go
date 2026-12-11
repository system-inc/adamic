package ir

import "reflect"

// ObjectSpreadMayThrow follows source storage, rather than making every spread
// exceptional because an unrelated getter exists. Unknown producers conservatively
// include the program's enumerable literal accessors. Class prototype getters are
// not own enumerable properties.
func (program *Program) ObjectSpreadMayThrow(literal ObjectLiteral) bool {
	if literal.Spread == nil {
		return false
	}
	throwing := false
	for _, class := range program.Classes {
		for _, accessor := range class.Accessors {
			throwing = throwing || class.Literal && accessor.Getter >= 0 && program.Functions[accessor.Getter].MayThrow
		}
	}
	if !throwing {
		return false
	}
	var data func(Expression, map[int]bool) bool
	data = func(expression Expression, seen map[int]bool) bool {
		switch typed := expression.(type) {
		case ObjectLiteral:
			return typed.Class == 0
		case Defined:
			return data(typed.Value, seen)
		case Narrow:
			return data(typed.Value, seen)
		case Unwrap:
			return data(typed.Value, seen)
		case Conditional:
			return data(typed.WhenTrue, seen) && data(typed.WhenNot, seen)
		case Read:
			if program.Locals[typed.Local].ExpressionAssigned {
				return false
			}
			for _, function := range program.Functions {
				for _, parameter := range function.Parameters {
					if parameter == typed.Local {
						return false
					}
				}
			}
			if seen[typed.Local] {
				return false
			}
			seen[typed.Local] = true
			defer delete(seen, typed.Local)
			found, safe := false, true
			visit := func(node any) {
				var stored Expression
				switch node := node.(type) {
				case Declare:
					if node.Local == typed.Local && !node.Uninitialized {
						stored = node.Value
					}
				case Assign:
					if node.Local == typed.Local {
						stored = node.Value
					}
				}
				if stored != nil {
					found = true
					safe = safe && data(stored, seen)
				}
			}
			spreadStorageWalk(reflect.ValueOf(program.Main), visit)
			for _, function := range program.Functions {
				spreadStorageWalk(reflect.ValueOf(function.Body), visit)
			}
			return found && safe
		default:
			// Every other expression isn't known to make a plain data object, so a getter may run.
		}
		return false
	}
	return !data(literal.Spread, map[int]bool{})
}

func spreadStorageWalk(value reflect.Value, visit func(any)) {
	switch value.Kind() {
	case reflect.Interface:
		if !value.IsNil() {
			spreadStorageWalk(value.Elem(), visit)
		}
	case reflect.Struct:
		visit(value.Interface())
		for index := 0; index < value.NumField(); index++ {
			spreadStorageWalk(value.Field(index), visit)
		}
	case reflect.Slice:
		for index := 0; index < value.Len(); index++ {
			spreadStorageWalk(value.Index(index), visit)
		}
	}
}
