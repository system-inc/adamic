# Select config value

Engine 4, task #yt4k145, at Adamic main
`acc5ff958729b5468a5fbcf883ef43f8380556c2` and TypeScript 6.0.3
`050880ce59e30b356b686bd3144efe24f875ebc8`.
Diagnostics reads. Adamic accepts the JavaScript changes.

The count lane at `a1ff6640` recorded six sites under `docs/rulings.md:11`.
The base apply reproduced these locations. The count is Seats' census.

- Rank 65, `builder.ts:1478:21`, the nested
  `toIncrementalBuildInfoCompilerOptions` in `getBuildInfo`.
- Rank 65, `commandLineParser.ts:2812:27`, `serializeOptionBaseObject`.
- Rank 65, `commandLineParser.ts:2998:17`,
  `convertToOptionsWithAbsolutePaths`.
- Rank 166, `builder.ts:1495:64`, `toReusableCompilerOptionValue`.
- Rank 183, `commandLineParser.ts:2977:50`, `formatSingleValue`.
- Rank 214, `commandLineParser.ts:2952:124`, `emitOption`.

The second and third sites are their functions' first stops in the count
lane's table. The first site is behind an earlier stop in `getBuildInfo`.

## Read selected values

`CompilerOptions` and `OptionsBase` permit
`[option: string]: CompilerOptionsValue | TsConfigSourceFile | undefined`.
The three rank 65 casts asserted away the source-file arm, to a union with
primitives. The other three casts have different target types. The
measured proposals for those three are in `tmp-audit/proposals.md`.

Each rank 65 site now reads `readCompilerOptionsValue(options[name])` in
the original expression position. Each edited file has one module-local
reader:

```ts
function readCompilerOptionsValue(
    value: CompilerOptions[string],
): CompilerOptionsValue {
    function hasNumericKind(
        input: CompilerOptions[string],
    ): input is NonNullable<CompilerOptions["configFile"]> {
        return typeof input === "object" && input !== null
            && !isArray(input) && typeof input.kind === "number";
    }
    return hasNumericKind(value) ? undefined : value;
}
```

On the declared union the numeric `kind` belongs to the source file. This
test keeps `null` and arrays, and a paths record such as
`{ kind: ["./k"] }` passes through by identity. The inline property check
left the source-file arm in the checked type. The module-local reader
type-checked, and its mirror lowered through Adamic.

tsc stores its `configFile` property as non-enumerable.
The builder visits own enumerable keys in sorted order. The parser's
two loops only read own enumerable keys. The ordinary config metadata
therefore doesn't reach the reader's source-file branch. The test runs
both sides with actual non-enumerable metadata, `outDir: null`, an own
`outDir: undefined`, paths, and the ordinary value arms. The compiler
options map is read in the same order. No table is edited, so
`adapter-table-mentions` does not apply.

## Enumerable caller values

A caller can make the source file enumerable. The reader supplies
`undefined` at the old read position. These are the observed differences
from the snapshots. The test checks outcomes and read order for both sides.

- Builder, a source file at `outDir`. The original normalization throws
  `TypeError: path.charCodeAt is not a function`. Normalizing the
  replacement value returns `".."` from the fixture's build-info directory.
- Builder, a source file at `target` or `strict`. The original keeps the
  object; the adapter keeps that result key with `undefined`.
- Serializer without path settings, a source file at `outDir` or
  `rootDirs`. The original keeps the object. The adapter keeps the map
  entry with `undefined`.
- Serializer with path settings, a source file at `rootDirs`. The error
  changes from `value.map is not a function` to
  `Cannot read properties of undefined (reading 'map')`. Both are
  TypeErrors reached after the same successful `Debug.assert`.
- Serializer with or without path settings, a source file at `strict` or
  `paths`. The original map contains the object. The adapted map contains
  `undefined` at the same key.
- Serializer with or without path settings, a source file at `lib`. The
  custom-list map has the same two TypeErrors as the path list above.
- Absolute-path conversion, an enumerable `configFile` or a source file at
  `rootDirs`, `target`, `strict`, `lib`, or `paths`. The original copies
  the object. The adapter keeps the result key with `undefined`.
- Absolute-path conversion, a source file at `outDir`. The original
  throws `Error: Debug Failure. False expression.` from `Debug.assert`.
  The adapted worker returns `undefined` at `outDir`.

For the other exercised cases the caller outcomes match. The builder
skips keys without an affectsBuildInfo option. The serializer reads and
drops an enumerable `configFile` on both sides. It obtains `undefined`
from the scalar custom map for a source file at `target` on both sides,
and with path settings it reaches the same failing string assertion for
a source file at `outDir`. A typed paths record holds arrays under its
string keys. The numeric probe reads `kind` when given a non-array
object. A caller-provided getter for that key can observe the probe.

## Verification

The planner pins each unique function, the builder's nesting, the loop
and branch headers, and each site's full statement. It rejects unstaged
changes to those nodes or a name collision. It checks both planned files
before either write and accepts its own byte-identical replay. The helper
is private. This changes JavaScript and adds no export or public
declaration.

The snapshot test reads the adapter's before and after refs. It runs the
functions in separate Node VM contexts with stock path and config helpers
and recording wrappers around the option object and option name map.
Text checks bind the exercised output to the full after snapshots.

The wrong versions are supplied for Loom. Treating null as a source file
fails the null row. Treating any own kind key as a source file fails the
paths row. Dropping the key at the absolute-path site fails the
enumerable configFile row. Omitting the builder statement check fails
its statement-drift refusal. The per-pass unit census, directory site
census, whole lane, JavaScript and declarations gates, value count,
main's every-head gates, and the four wrong-version jobs remain Loom's.
