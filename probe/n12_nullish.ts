type Wide = { readonly v: readonly number[] | string | null };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1] };
const list: readonly Bare[] = [held, full];
const show = (one: Wide): string => String(one.v === null) + String(one.v === undefined);
const maybe: { readonly own: readonly number[] | null } | undefined = list.length > 1 ? { own: held.v } : undefined;
const value: readonly number[] | string | null | undefined = maybe?.own;
console.log(String(value === null) + String(value === undefined));
