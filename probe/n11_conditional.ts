type Wide = { readonly v: readonly number[] | string | null };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1] };
const list: readonly Bare[] = [held, full];
const show = (one: Wide): string => String(one.v === null) + String(one.v === undefined);
const own: readonly number[] | null = held.v;
const value: readonly number[] | string | null = list.length > 1 ? own : 'a';
console.log(String(value === null));
