type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
function* make(): Generator<readonly number[] | string | null, void, undefined> { yield held.v; yield 'a'; yield full.v; }
for (const one of make()) console.log(one === null ? 'null' : 'there');
