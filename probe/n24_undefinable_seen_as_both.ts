type Wide = { readonly v: readonly number[] | string | null };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1] };
const list: readonly Bare[] = [held, full];
const show = (one: Wide): string => String(one.v === null) + String(one.v === undefined);
type Maybe = { readonly v: readonly number[] | undefined };
type Both = { readonly v: readonly number[] | null | undefined };
function read(one: Both): string { return String(one.v === null) + String(one.v === undefined); }
const none: Maybe = { v: undefined };
console.log(read(none));
