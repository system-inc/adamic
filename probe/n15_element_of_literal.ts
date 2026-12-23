type Wide = { readonly v: readonly number[] | string | null };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1] };
const list: readonly Bare[] = [held, full];
const show = (one: Wide): string => String(one.v === null) + String(one.v === undefined);
const values: readonly (readonly number[] | string | null)[] = [held.v, 'a', full.v];
console.log(values.map((one) => String(one === null)).join(' '));
