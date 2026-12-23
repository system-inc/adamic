type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
function read(value: Loose['v']): string { return value === null ? 'null' : value === undefined ? 'undefined' : 'there'; }
const table = new Map<string, readonly number[]>();
console.log(read(held.v) + ' ' + read(table.get('a')) + ' ' + read(full.v));
