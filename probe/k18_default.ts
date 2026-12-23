type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
function read(value: readonly number[] | string | null = held.v): string { return value === null ? 'null' : 'there'; }
console.log(read() + read('a') + read(full.v));
