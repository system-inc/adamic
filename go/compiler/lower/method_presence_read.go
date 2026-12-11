package lower

import "github.com/system-inc/adamic/go/compiler/ir"

// methodPresenceRead keeps the receiver's effects and the runtime presence result when needed.
// present is nil when construction has already proved the method is there.
type methodPresenceRead struct {
	effects []ir.Statement
	present ir.Expression
}

// then is result after the receiver's effects.
func (read methodPresenceRead) then(result ir.Expression) ir.Expression {
	if len(read.effects) == 0 {
		return result
	}
	return ir.Effects{Body: read.effects, Result: result}
}
