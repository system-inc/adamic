# Mutants for the bind of an absent method (#1k4z29h, #8vptg16)

Each mutant is one exact edit, run on a Linux box against TestBindOfAbsentMethodAgreesWithNode, then put back.

- **The throw put back to the panic.** In internal/native/emit_expressions.go's boundMethod, pass
  `"method "+expression.Name+" is absent"` to `e.checkDefinedWhen` in place of `bindAbsentMessage`. Every
  absent row goes red natively, sanitized and released: each ends with exit 70 and "adamic: panic: method weigh
  is absent", main's stop before #8vptg16, where Node prints its TypeError and goes on, or, uncaught, ends on
  the TypeError's own text. The JavaScript backend stays green, as do optional, optional_field and the present
  rows.
- **The TypeError's words changed.** bindAbsentMessage's `(reading 'bind')` made `(reading 'call')`. The rows
  that print the message (caught_message, caught_message_field, fixed_argument_message, through_function,
  through_finally) and the uncaught pair go red natively; the rows that print only "threw" stay green, which
  shows the words are held only by the rows that read them.
- **The emitter's check dropped.** Remove the `e.checkDefinedWhen(...)` line before `return makeValue()`. The
  absent rows end on closure.c's backstop, "adamic: panic: runtime invariant broken: a bound method has no
  code to call", with no AddressSanitizer report, which is the backstop holding; the fixed-argument rows
  also print "note" first, since the fixed argument now runs before the stop.
- **Lowering doesn't count the bind as a throw.** internal/ir/bound_method.go's Throws made `return false`.
  through_function goes red natively: bindOf is no longer a function a throw can leave, so the call in the
  try doesn't test for one, and the throw is missed where Node's catch takes it.
- **adamicBindMethod's throw dropped** (#wrvgvbd). In internal/javascript/javascript.go's adamicBindMethod, put
  back `if (optional && fn == null) return undefined;` in place of the check that throws Node's TypeError for a
  non-optional bind of an absent method. The fixed-argument rows go red on the JavaScript backend, which prints
  "note" before the throw: it makes the bound closure, running the fixed argument, before anything reads the
  absent method, where Node throws reading bind off undefined first.
