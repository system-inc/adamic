type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
const a: readonly number[] | string | null = held.v || 'empty';
const b: readonly number[] | string | null = held.v && 'full';
const c: readonly number[] | string | null = full.v && held.v;
console.log(`${typeof a} ${String(b === null)} ${String(c === null)}`);
