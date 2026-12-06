package lower

import "fmt"

type ArrayLayout struct{ Fields []NodeArrayField }

func (layout ArrayLayout) Read(field string) (NodeArrayField, error) {
	for _, slot := range layout.Fields {
		if slot.Name == field {
			return slot, nil
		}
	}
	return NodeArrayField{}, fmt.Errorf("stage 0 can't lower NodeArray metadata field %s yet", field)
}
