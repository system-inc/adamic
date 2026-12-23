type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
function pick(flag: boolean): string { const value: readonly number[] | string | null = flag ? held.v : full.v; return value === null ? 'null' : 'there'; }
console.log(pick(true) + pick(false));
