type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
async function make(): Promise<readonly number[] | null> { return held.v; }
const wide: readonly number[] | string | null = await make();
console.log(wide === null ? 'null' : 'there');
