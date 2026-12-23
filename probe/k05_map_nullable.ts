type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
type Table = ReadonlyMap<string, number> | null;
function size(value: Table | string): string { return typeof value === 'string' ? value : value === null ? 'null' : String(value.size); }
const none: Table = null;
const some: Table = new Map([['a', 1]]);
console.log(size(none) + size(some));
