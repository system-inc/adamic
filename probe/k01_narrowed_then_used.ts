type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
function size(one: Wide): string { if (typeof one.v === 'string') return one.v; const list = one.v; return list === null ? 'null' : String(list.length); }
console.log(size({ v: null }) + size({ v: [1, 2] }) + size({ v: 'a' }));
