# Computed options copy

Adamic's Nov 17 ruling for #w743639, item L, authorizes making the
`computedOptions` record once from the fixed `_computedOptions` table.
The record keeps its annotation and declaration position. Its initializer
reads the 26 members by name, in the order of the table. The members and
their callbacks and dependency arrays are shared. The existing by-name
reads continue to use the fixed table.

The value-identical premise is zero writes to either table or its member
slots after the copy and zero identity comparisons involving the two
tables or their members. The command-line parser enumerates the same keys
in order and reads the same members through the record, including the
optional dependency lookup for a key that may be absent.

`adapt.cjs` uses the stock TypeScript 6.0.3 AST to find the top-level
statement and checks its exact text. It derives the ordered list from the
fixed table and checks it against the 26 keys pinned by
`99-seats-build22-97-fixed-dependency-keys`. An already applied statement
keeps its bytes. Adaptation 97 supplies the fixed type constraint and
mapped parameter.
