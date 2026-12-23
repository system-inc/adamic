type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
function hold<T>(value: T): { readonly held: T | string } { return { held: value }; }
const got = hold<readonly number[] | null>(held.v);
console.log(got.held === null ? 'null' : 'there');
