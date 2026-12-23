type Wide = { readonly v: readonly number[] | string | null };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1] };
const list: readonly Bare[] = [held, full];
const show = (one: Wide): string => String(one.v === null) + String(one.v === undefined);
function same(left: readonly number[] | string | null, right: readonly number[] | null): string { return String(left === right); }
console.log(same(null, held.v) + same(held.v, null) + same(full.v, full.v));
