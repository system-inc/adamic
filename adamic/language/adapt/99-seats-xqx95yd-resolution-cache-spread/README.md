# Resolution cache spread, family 239

Task #xqx95yd, TypeScript 6.0.3, at
src/compiler/moduleNameResolver.ts:1302:9. The firststops table at
374ef84c assigns one refusal and six first-stopping units to this site,
three each for the module and type-reference resolution cache factories.

The return keeps the caller's package cache spread first. It copies the
local caches' members in their original first-insertion order, with
clear and update taking the joining factory's own final values. This
avoids the second-spread refusal at go/compiler/lower/object.go:30.

The readonly views use #rv75m9k road B at a new site, following
99-method-value-views. Each view aliases the original const cache. No
call is added, and each explicit method field receives the same unbound
function object as the stock spread. The directory map is read directly.
The stock witness compares ordered own keys, function text, identity and
unbound calls for both factories, with default and caller caches.

The package spread still copies caller-only keys, including symbols,
and reads each getter at the original point. If a copied key collides,
the same final value replaces it in its first position. With no clear
key on the supplied cache, the directory members still place clear
before update and the map, as stock does.

The adapter pins exactly one outer return in each cache producer. It
walks nested control flow and skips nested functions and classes.
The verified top-level return has the original shorthand member order.
The reader's order-drift-exact.patch and producer-drift.patch fixtures
both refuse on apply and replay. The two cache factory declarations
(each producer's name and its declared return type), the interface
member kinds and the joining factory's statements are also pinned.
Mixed line endings and
partial application refuse.

adapter-table-mentions: this adapter relies on no table declared by tsc.

The six units move to a later stop, measured at ac3d2d66 by both unit
census passes (J-6rg065b entry, J-q1aktdh directory): each clears its
`moduleNameResolver.ts:1302:9` stop and now first stops at
`moduleNameResolver.ts:1123:11`, NotYet "a function value that captures
the variable its own initializer declares" (family 118 on the Nov 22
meter), in createModuleResolutionCache and
createTypeReferenceDirectiveResolutionCache, three units each. That reason
is on the meter's reason list, so it is an exposure, not a new stop
(Adamic's Nov 22 rule), and 0 units newly stop.
Loom measures both unit census passes and the site census, checks the
restoring control, the value count, the declaration and JS gates, and
the whole lane and every-head gates. The JS comparison expects only the
two aliases and the return members to change.

Loom also runs six wrong versions with controls. The direct-body search
misses the reader's branches. The other variants write the caller cache
out, move clear or update, omit the line-ending check, or read a method
directly. The direct read restores the Round 01 lowering stop.

Compiler's Nov 30 #xqx95yd ruling places the view road under the split.
A reader reads the head before Compiler accepts it.
