# for...in over a computed key (#ttkhftg)

**F1, the raw Node.Text back.** In go/compiler/lower/lowering_library_for_in.go's plainEnumerableObject, the key named by
methodName and numericFieldName made main's `name := property.Name()` with `name.Text()` again. A computed key panics,
"compiler bug: Unhandled case in Node.Text: *ast.ComputedPropertyName". Red: `TestForInComputedKey/inline_enum.ts` and
`string_computed.ts` (the panic ends the test binary at the first computed row it meets). `record_key.ts` stays green, since a record never reaches plainEnumerableObject.
