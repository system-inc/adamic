# Optional strings, families 215 and 216

This adapter takes O1, family 215, at moduleNameResolver.ts:2121:21 in
the a1ff6640 tree. It retypes the internal tryExtractTSExtension result
to Extension | undefined and uses postfix ! under the existing guard.
The form follows the lane build22-47 round 03 resolver proposal.

Rulings :11, :30 and :50 cover primitive casts, brands and postfix !.
Stock tsc erases the result annotation and assertion, so the JavaScript
is identical. Adamic inserts a check for ! under ruling :50. Each of the
seven extensions accepted by the resolver's guard appears in the
extractor list. Both use fileExtensionIs, so a candidate reaching the
assertion has a defined extension. Node and the plain builds agreed on
all seven suffixes, the overlapping endings and the fallback.

O2, family 216, stays at tsbuildPublic.ts:611:125. The solution builder's
getBuildInfo closure can receive an undefined config path. Stock returns
from the closure on that path, so adding ! would change when it stops.
O2 stays refused under :30 (Adamic, #yt4k145, Nov 29 22:58Z).

The adapter pins the extractor and its @internal tag, the three lists,
the resolver guard, lookup predecessor and cast, and the helper bodies
in read-only path.ts and core.ts. It screens proof bindings by AST
declaration and call site, and pins the reviewed mentions in the two
edited files, including quoted names. The fresh-array producer is
pinned by its body. It
refuses drift or partial application before writing. A replay writes
nothing. The prior count lists O1 as its unit's first stop and O2 as a
later stop. The O1 unit, `loadFileNameFromPackageJsonField`, clears in
both unit census passes (J-jt5kegp, J-ketetdn).
The adapter requires CRLF line endings throughout the four files it
reads, so it refuses a mixed file and a uniform LF file alike; all four
are CRLF at the pin and the edits insert no line break. Mentions of the
proof names outside the two edited files (`parser.ts` and
`stringCompletions.ts`) are audited at the pin, not screened, and the
cast's `!` is a check, so a drift there stops loudly.

This adaptation assumes the standard library's intrinsics are unmodified.
The reader's host callback that replaces `String.prototype.indexOf` is
outside that assumed contract (Correctness, Nov 30 on #yt4k145), the line
Adamic drew on Nov 23, and it fails closed: the `!` is a check.

adapter-table-mentions: three tsc extension tables, reviewed below.

### Reviewed mentions at 3bdaaaff

Locations are from the snapshot after dynamic-key-members. The short
names in this inventory stand for the following exact identifiers:

- Extractor: `supportedTSExtensionsForExtractExtension`
- Implementation: `supportedTSImplementationExtensions`
- Declaration: `supportedDeclarationExtensions`

**Extractor**

- `src/compiler/utilities.ts:7664`, `tryExtractTSExtension`.
  `find(Extractor, extension => fileExtensionIs(fileName, extension))`
  reads a string and returns the matching string or undefined.
- `src/compiler/utilities.ts:10054`, module declaration of Extractor.
  It initializes the array with seven string enum members.

**Implementation**

- `src/compiler/utilities.ts:10063`, module declaration of
  Implementation. It initializes the array with four string enum members.
- `src/compiler/utilities.ts:10117`, `hasImplementationTSFileExtension`.
  `some(Implementation, extension => fileExtensionIs(fileName, extension))`
  reads strings through the predicate and returns a boolean.
- `src/compiler/moduleNameResolver.ts:104`, module import of
  Implementation from `./_namespaces/ts.js`. This introduces a binding.
- `src/compiler/moduleNameResolver.ts:204`, `extensionsToExtensionsArray`.
  `result.push(...Implementation)` copies primitive strings.
- `src/compiler/moduleNameResolver.ts:2117`,
  `loadFileNameFromPackageJsonField`. The call
  `fileExtensionIsOneOf(candidate, Implementation)` reads strings
  through `fileExtensionIs` and returns a boolean.
- `src/services/stringCompletions.ts:151`, module import of
  Implementation. This introduces a binding and is audited at the pin.
- `src/services/stringCompletions.ts:886`,
  `getFilenameWithExtensionOption`. The pin-time call
  `fileExtensionIsOneOf(name, Implementation)` reads strings and
  chooses a completion path by its boolean result.

**Declaration**

- `src/compiler/utilities.ts:10061`, module declaration of Declaration.
  It initializes the array with three string enum members.
- `src/compiler/parser.ts:346`, module import of Declaration.
  This introduces a binding and is audited at the pin.
- `src/compiler/parser.ts:10548`, `getDeclarationFileExtension`.
  The pin-time call
  `getAnyExtensionFromPath(fileName, Declaration, /*ignoreCase*/ false)`
  passes the list to its worker, which compares individual suffix strings
  and returns the matching string or the empty string.
- `src/compiler/moduleNameResolver.ts:102`, module import of Declaration
  from `./_namespaces/ts.js`. This introduces a binding.
- `src/compiler/moduleNameResolver.ts:206`, `extensionsToExtensionsArray`.
  `result.push(...Declaration)` copies primitive strings.
- `src/compiler/moduleNameResolver.ts:2118`,
  `loadFileNameFromPackageJsonField`. The call
  `fileExtensionIsOneOf(candidate, Declaration)` reads strings through
  `fileExtensionIs` and returns a boolean.

The two spreads read primitive strings into a fresh array. That array
crosses to the host's `readDirectory`. Pin-time evidence confirms the
host can retain the new array and its copies of the seven strings.

Loom runs the sealed lane suite, both unit census passes, site census,
public declarations and stock JS comparisons, and the every-head gates.
Wrong versions widen the extractor, skip the guard pin, drop a screen,
or restore the cast. Loom runs those with controls and checks the
restoring census.
Correctness reads before Compiler accepts.
