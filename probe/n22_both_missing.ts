type Wide = { readonly v: readonly number[] | string | null };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1] };
const list: readonly Bare[] = [held, full];
const show = (one: Wide): string => String(one.v === null) + String(one.v === undefined);
type Both = { readonly v: readonly number[] | null | undefined };
type Loose = { readonly v: readonly number[] | string | null | undefined };
function read(one: Loose): string { return String(one.v === null) + String(one.v === undefined); }
const nil: Both = { v: null };
const none: Both = { v: undefined };
console.log(read(nil) + ' ' + read(none));
