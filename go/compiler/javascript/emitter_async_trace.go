package javascript

import "github.com/system-inc/adamic/go/compiler/ir"

// tracedAwait preserves the real await turn while handing the tracing activation back to
// its synchronous caller, then reattaching it on either resumption edge.
func (javascriptEmitter *emitter) tracedAwait(at *ir.Statement, wait ir.Await, local int) {
	operand := javascriptEmitter.temporary()
	javascriptEmitter.line("const %s = %s;", operand, javascriptEmitter.value(wait.Value))
	if local >= 0 {
		javascriptEmitter.declare(local, "undefined")
	}
	javascriptEmitter.line("%s;", javascriptEmitter.options.Suspend())
	javascriptEmitter.line("try {")
	javascriptEmitter.indent++
	if local >= 0 {
		javascriptEmitter.line("%s = await %s;", javascriptEmitter.variable(local), operand)
	} else {
		javascriptEmitter.line("await %s;", operand)
	}
	javascriptEmitter.indent--
	javascriptEmitter.line("} finally {")
	javascriptEmitter.line("\t%s;", javascriptEmitter.options.Resume())
	javascriptEmitter.line("}")
	if local >= 0 {
		javascriptEmitter.markLine(at, 1)
	}
}

// tracedYield is tracedAwait's twin for a generator: the step that ran the body to this yield gets
// the tracing activation back before the consumer goes on, and whatever comes back into the body
// here reattaches it, a next() going on after the yield or a return() closing the generator, whose
// finally then leaves through the function's own. The yield's point was marked before this, so it
// is the body's last point before it parks. The yield is a statement, so a value next(x) sends in is
// dropped: lowering refuses a yield's result as a value until #qk8rztp S5, and when S5 lifts that,
// this has to carry the sent value out of the try (`const sent = yield v`).
func (javascriptEmitter *emitter) tracedYield(yield ir.Yield) {
	value := javascriptEmitter.temporary()
	javascriptEmitter.line("const %s = %s;", value, javascriptEmitter.value(yield.Value))
	javascriptEmitter.line("%s;", javascriptEmitter.options.Suspend())
	javascriptEmitter.line("try {")
	javascriptEmitter.line("\tyield %s;", value)
	javascriptEmitter.line("} finally {")
	javascriptEmitter.line("\t%s;", javascriptEmitter.options.Resume())
	javascriptEmitter.line("}")
}
