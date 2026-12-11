package javascript

import "fmt"

func (javascriptEmitter *emitter) localReady(local int) string {
	if javascriptEmitter.program.Locals[local].Captured && !javascriptEmitter.program.Locals[local].Global {
		if javascriptEmitter.function != nil {
			for index, captured := range javascriptEmitter.function.Environment {
				if captured == local {
					return fmt.Sprintf("self.cells[%d].ready", index)
				}
			}
		}
		return javascriptEmitter.cellName(local) + ".ready"
	}
	return readyName(local)
}
