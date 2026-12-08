package main

import "strings"

// jtype is a type the scan proved. A nil type is unknown, and unknown is never annotated and
// never used to justify rewriting ==.
type jtype struct {
	kind   string
	elem   *jtype
	fields []jfield
}

func (kind *jtype) string() string {
	if kind == nil {
		return ""
	}
	switch kind.kind {
	case "number", "string", "boolean", "undefined", "null":
		return kind.kind
	case "array":
		inner := kind.elem.string()
		if inner == "" {
			return ""
		}
		if strings.Contains(inner, " ") {
			return "(" + inner + ")[]"
		}
		return inner + "[]"
	case "object":
		if len(kind.fields) == 0 {
			return ""
		}
		parts := make([]string, 0, len(kind.fields))
		for _, field := range kind.fields {
			rendered := field.fieldType.string()
			if rendered == "" || !identText(field.name) {
				return ""
			}
			parts = append(parts, field.name+": "+rendered)
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	case "union":
		return ""
	default:
		return ""
	}
}
