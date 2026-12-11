package lower

import "github.com/system-inc/adamic/go/compiler/ir"

// A for's initializer is a block before its loop; consecutive labels share the same iteration.
// Mutates: body is the statement list labeled has just lowered, whose iteration takes the label where it stands.
func labelIteration(body []ir.Statement, name string) bool {
	for index := range body {
		switch statement := body[index].(type) {
		case ir.Loop:
			statement.Labels = append(statement.Labels, name)
			body[index] = statement
			return true
		case ir.ForOf:
			statement.Labels = append(statement.Labels, name)
			body[index] = statement
			return true
		case ir.Block:
			if labelIteration(statement.Body, name) {
				return true
			}
		case ir.Labeled:
			if labelIteration(statement.Body, name) {
				return true
			}
		default:
			// Any other statement, a for's initialization among them, isn't the iteration, so the walk goes on.
		}
	}
	return false
}
