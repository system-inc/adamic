# Fixed-tag parameter proof

For a fixed tag, a never-assigned parameter can use the union of tags proved at its direct call sites. The fixed-tag classifier and its allocation reach are shared by lowerings of the same checker and loaded program. Set `ADAMIC_TAG_FIXED_TRACE=1` to print each retained write as a `TAGFIXED` row with its location and reason.

The public `.d.ts` is the contract. A host callback or an API caller's transformer that changes a readonly `kind` is outside that contract. Calls through function values can use this premise only when the program never uses a writing builtin as a value.

Adamic's premise on #db79g62 also applies to exported declarations whose leading JSDoc bears the `@internal` tag that `stripInternal` takes out of the public `.d.ts`. An outside caller reaching such a function through the runtime `ts` namespace is off the API's contract. A program use as a value or an `arguments` read still leaves the function's callers untracked.
