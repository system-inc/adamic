type Wide = { readonly v: readonly number[] | string | null };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1] };
const list: readonly Bare[] = [held, full];
const show = (one: Wide): string => String(one.v === null) + String(one.v === undefined);
function read(one: Wide): string { return typeof one.v + ' ' + String(one.v ?? 'missing') + ' ' + JSON.stringify(one); }
console.log(read(held));
