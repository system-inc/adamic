# Measure 15 writable Node fields

Scratch adaptation for the entry census. Apply at the end of the stage 3
adaptation sequence. The edit removes one `readonly` modifier from each
listed property signature. All 15 are declared directly on their named
interfaces in pinned TypeScript 6.0.3.

The line references below are for the pinned upstream `src/compiler/types.ts`.
The adapter prints the actual line of each declaration in the adapted tree
when it runs. It locates declarations by interface and property name.

| Interface | Field | Upstream line |
| --- | --- | ---: |
| PropertySignature | initializer | 1928 |
| MissingDeclaration | modifiers | 3363 |
| ClassStaticBlockDeclaration | modifiers | 2181 |
| NamespaceExportDeclaration | modifiers | 3774 |
| IndexSignatureDeclaration | modifiers | 2168 |
| ConstructorDeclaration | type | 2127 |
| ConstructorDeclaration | typeParameters | 2126 |
| GetAccessorDeclaration | typeParameters | 2146 |
| SetAccessorDeclaration | typeParameters | 2159 |
| SetAccessorDeclaration | type | 2160 |
| MethodDeclaration | exclamationToken | 2116 |
| ParameterDeclaration | type | 1901 |
| PropertyDeclaration | type | 1939 |
| StringLiteral | singleQuote | 2370 |
| ImportTypeAssertionContainer | assertClause | 2201 |
