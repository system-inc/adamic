# optional_dynamic_receiver mutants (#0q0cv0m)

Each mutant replaces one exact line, checked to occur once, runs `go test -run TestOptionalDynamicReceiver
./go/tests/oracle/`, and is put back from a copy of the head file. A red counts only beside the same pin green
at head.

- M1, the null arm dropped from the condition. In go/compiler/lower/lowering_nullable_objects.go's optionalDynamicProperty,
  `missing := ir.Binary{Operator: ir.Or, Left: ir.IsNull{Value: held}, Right: ir.IsUndefined{Value: held}}`
  becomes `missing := ir.IsUndefined{Value: held}`. Red: TestOptionalDynamicReceiverAgreesWithNode's
  null_receiver.ts and null_only.ts, at `show(null)` on both backends, and unknown_field.ts on the JavaScript
  backend only: natively a Holder | null is a pointer whose null is NULL, which boxes as undefined.
- M2, the undefined arm dropped. The same line becomes `missing := ir.IsNull{Value: held}`. Red:
  TestOptionalDynamicReceiverAgreesWithNode's null_receiver.ts, at `show(undefined)` on both backends,
  unknown_field_nullish.ts on both, and unknown_field.ts natively, where its null boxed as undefined.
- M3, propertyRead not calling the helper. In go/compiler/lower/object.go, `keyRead = lowering.optionalDynamicProperty`
  becomes `keyRead = lowering.dynamicProperty`, the read main made. Red: every ?. row of
  TestOptionalDynamicReceiverAgreesWithNode, null_receiver.ts, null_only.ts, unknown_field.ts and
  unknown_field_nullish.ts. present_control.ts has no ?. and stays green.

M1, M2 and M3 each leave TestOptionalDynamicReceiverChainStops green: chain.ts, value?.label.length, is
optional_chain.go's and stops there before any key read, so it never reaches this head's helper.

  M3's red on null_receiver.ts and null_only.ts holds only while family 68's record road (recordOptionalRead)
  isn't on main. Once it is, those two rows, whose Options is a record, read through 68's road and not this
  helper, and unknown_field.ts and unknown_field_nullish.ts, whose Holder is no record, are this head's proof.
