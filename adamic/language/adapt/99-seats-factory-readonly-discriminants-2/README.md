# Readonly command-line option descriptions

Compiler's Nov 16, 2026 16:37:52Z ruling on #b5w3ycg applies readonly
types to internal views. Kirk and Adamic's Oct 5, 2026 ruling in
documentation/rulings.md:97 makes writable locations invariant and readonly
locations covariant.

The earlier adapter made the option discriminant readonly.
J-mv8e1jb then named defaultValueDescription as the next writable
field at these five sites. The full base at 776b3d36 has the same
coordinates. The checker field audit found one failing field per site.

| Family | Site in commandLineParser.ts | Expression                                   |
| ------ | ---------------------------- | -------------------------------------------- |
| 105    | 2595:32                      | option as CommandLineOptionOfListType        |
| 105    | 3854:78                      | opt as CommandLineOptionOfCustomType         |
| 223    | 2590:86                      | option as TsConfigOnlyOption                 |
| 224    | 1906:66                      | opt.element as CommandLineOptionOfCustomType |
| 225    | 2107:63                      | opt as CommandLineOptionOfCustomType         |

This adapter serves all five sites. It adds readonly to the five
internal declarations of defaultValueDescription. TsConfigOnlyOption
and CommandLineOptionOfListType inherit the base declaration.
Sites 1906:66, 2107:63 and 3854:78 are held by their union members'
own readonly declarations, so the base declaration alone restores
only 2590:86 and 2595:32 (Compiler, Nov 30 on #b5w3ycg).
The reference audit found construction initializers and reads, with
zero post-construction writes. The published declaration file names
neither the field nor its owners. The audit excluded no site.

The adapter pins each changed property signature by its AST node
and text. It refuses drift and a second application before writing.
The edit is type-only and stock transpileModule emits identical
JavaScript. The test reads this adapter's before and after refs.

The first-stop census J-2psb1ys names zero units at these sites.
The unit census is expected to clear zero units. The site-level census
will measure the five casts and any subsequent stops.
