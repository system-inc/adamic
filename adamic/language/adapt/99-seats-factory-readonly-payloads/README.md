# Readonly factory payloads

Compiler's Nov 16, 2026 16:37:52Z ruling on #b5w3ycg, parts (b) and
(c), calls for truthful readonly declarations for read-only views. This
applies the mutable invariance rule in documentation/rulings.md at the Nov 29 pin.

## Built sites

- Family 107, tsbuildPublic.ts:1701:18 and :1702:18. Both variants'
  fileInfos properties become readonly. Their arrays are already readonly.
  Each property has one object-literal initialization.
- Family 109, parser.ts:10655:47 and :10659:43. PragmaPseudoMap's
  arguments property becomes readonly. It has three object-literal
  initializations.

All three properties are internal. The change is type-only and stock tsc
emits byte-identical JavaScript for the touched files.

## Stops

- Family 49, checker.ts:20758:73, :20759:75, :20801:100 and :20801:140.
  The target properties have six assignments that stock tsc rejects with
  TS2540 under a readonly declaration. TypeReference.target is also public.
- Family 228, binder.ts:1014:195. The parent properties are already
  declared readonly. Mutable<HasContainerFlags> makes them writable in the
  binder view. The later 99-seats-scout24-writable-node-flags adapter pins
  the full bindContainer declaration, including that parameter type.

The adapter requires the expected TypeScript 6.0.3 declaration nodes and
text. It refuses drift and an already adapted input before writing either
file.
