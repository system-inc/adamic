# Mutants for the bind of an absent method (#1k4z29h, #8vptg16)

Each mutant is one exact edit, run on a Linux box against TestBindOfAbsentMethodAgreesWithNode with
`ADAMIC_GATE_UNCACHED=1`, then put back (J-hq02nvw, every one red as written here, the control green).

- **The throw put back to the panic.** In go/compiler/native/emit_expressions.go's boundMethod, pass
  `"method "+expression.Name+" is absent"` to `nativeEmitter.checkDefinedWhen` in place of `bindAbsentMessage`. The ten
  absent rows go red natively, sanitized and released: each ends with exit 70 and "adamic: panic: method weigh
  is absent", main's stop before #8vptg16, where Node prints its TypeError and goes on, or, uncaught, ends on
  the TypeError's own text. optional, optional_field and the two present rows stay green.
- **The TypeError's words changed.** bindAbsentMessage's `(reading 'bind')` made `(reading 'call')`. The seven
  rows that print or end on the message go red natively: caught_message, caught_message_field,
  fixed_argument_message, through_function, through_finally, uncaught and uncaught_field. spread_method,
  spread_field and fixed_argument, which print only "threw", stay green.
- **The emitter's check dropped.** Remove the `nativeEmitter.checkDefinedWhen(...)` call before `return makeValue()`. The
  ten absent rows end on closure.c's backstop, "adamic: panic: runtime invariant broken: a bound method has no
  code to call", with no AddressSanitizer report, which is the backstop holding. The fixed-argument rows print
  "note" first, since the fixed argument now runs before the stop, and through_function prints "bound", since
  the bind no longer stops where it's made.
- **Lowering and the flow graph don't count the bind as a throw.** go/compiler/ir/bound_method.go's Throws made
  `return false`. through_function alone goes red, natively: bindOf is no longer a function a throw can
  leave, so its caller in the try never tests for one and calls the closure that was never made. Sanitized,
  that's UBSan's member access within a null `adamic_closure`; released, the run dies. The count is what
  keeps a throw out of a function from being missed.
- **adamicBindMethod's throw dropped** (#wrvgvbd). In go/compiler/javascript/javascript.go's adamicBindMethod, put
  back `if (optional && fn == null) return undefined;` in place of the check that throws Node's TypeError for a
  non-optional bind of an absent method. Eight rows go red on the JavaScript backend, which makes the bound
  closure and throws "TypeError: fn is not a function" only when it's called: caught_message,
  caught_message_field, fixed_argument, fixed_argument_message, through_function, through_finally, uncaught
  and uncaught_field. fixed_argument prints "note" before "threw", and through_function prints "bound".
  spread_method and spread_field stay green, since a throw at the call still prints "threw".
