type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
const make: () => readonly number[] | string | null = () => held.v;
console.log(make() === null ? 'null' : 'there');
