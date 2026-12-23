type Wide = { readonly v: readonly number[] | string | null };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1] };
const list: readonly Bare[] = [held, full];
const show = (one: Wide): string => String(one.v === null) + String(one.v === undefined);
type Held = { readonly v: string | null };
type Seen = { readonly v: string | number | null };
function read(one: Seen): string { return String(one.v === null) + String(one.v === undefined); }
const none: Held = { v: null };
console.log(read(none));
