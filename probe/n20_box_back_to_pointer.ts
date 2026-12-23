type Wide = { readonly v: readonly number[] | string | null };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1] };
const list: readonly Bare[] = [held, full];
const show = (one: Wide): string => String(one.v === null) + String(one.v === undefined);
function back(one: Wide): readonly number[] | null { return typeof one.v === 'string' ? [] : one.v; }
const wide: Wide = { v: null };
const got = back(wide);
console.log(got === null ? 'null' : String(got.length));
