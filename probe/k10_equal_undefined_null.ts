type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
const table = new Map<string, readonly number[]>();
function same(left: readonly number[] | undefined, right: readonly number[] | null): string { return String((left as unknown) === (right as unknown)); }
const missing = table.get('a');
const none: readonly number[] | null = held.v;
const wideLeft: readonly number[] | null | undefined = missing;
const wideRight: readonly number[] | null | undefined = none;
console.log(String(wideLeft === wideRight));
