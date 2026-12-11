# Family 2 accessor array arm

Compiler's Nov 30 2026 11:48:49Z decision on #bbssdcy coordinates the
class overload and its private implementation. A reader reads the head
before Compiler accepts it.

The site at checker.ts:10903:32 returns the producer's AccessorDeclaration[]
as a union with a writable (T | AccessorDeclaration)[] arm. That view
could write T where AccessorDeclaration is read. Adamic reports this in
go/compiler/lower/invariance.go:1886, with the mutable-slot words at
1917-1918 and Refused at 1935.

The type-only edit adds readonly to the array arm of the class overload
(checker.ts:10807), the implementation signature (:10829) and the
returned serializePropertySymbol (:10830). The interface overload keeps
T | T[]. The emitted JavaScript is byte-identical. These three annotations
are local to createTypeChecker.

## Writers and callers

The producer creates result at :10851, pushes a setter at :10871 and a
getter at :10891, and hands off the array at :10903. The two writes use
the producer's original mutable AccessorDeclaration[] type.

Exactly three call-result types move:

- :9357:53, makeSerializePropertySymbol with useAccessors true, returns
  the serializer bound to serializePropertySymbolForClass. Its only
  callers are the next two. Its array arm becomes readonly
  (ClassElement | AccessorDeclaration)[].
- :9975:29, the truncation caller, gets ClassElement |
  AccessorDeclaration | readonly (ClassElement | AccessorDeclaration)[].
  Its result is checked with isArray at :9977, spread into elements at
  :9978, or pushed as one element at :9981.
- :9988:25, the ordinary caller, gets the same type. It checks isArray
  at :9990, spreads into elements at :9991, or pushes one at :9994.

Both spreads read the returned array and write to the separate elements
array. The false factory call at :9358 and the worker call at :10989
keep their types. The interface wrapper calls at :9976 and :9989 keep
TypeElement | TypeElement[].

## Proof and scope

The base probe reproduced the mutable array-element refusal for the
same types. The readonly probe built and agreed with Node. Stock tsc
accepted the coordinated overlay with zero new diagnostics. Changing
only the nested return would fail at :10830 with TS2322.
The adapter matches the three type nodes, both pushes and the reader
paths by structure and text. It refuses drift, an already adapted
input, mixed line endings and a bare CR before writing.
The shadowed guard rows check the stock isArray import by symbol on both
snapshots, and the factory alias row checks the two pinned factory bindings.

This head covers one refusal-scan site and zero lowering-phase sites,
with zero other sites in scope. Site-level and unit census confirmation,
declarations-identical, the whole lane, every-head gates and wrong
versions are owed on the build machines.
