type Wide = { readonly v: readonly number[] | string | null };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1] };
const list: readonly Bare[] = [held, full];
const show = (one: Wide): string => String(one.v === null) + String(one.v === undefined);
type Loose = { readonly v: readonly number[] | string | null | undefined };
function back(one: Loose): readonly number[] | null | undefined { return typeof one.v === 'string' ? [] : one.v; }
const none: Loose = { v: undefined };
const nil: Loose = { v: null };
const a = back(none);
const b = back(nil);
console.log(`${String(a === undefined)} ${String(a === null)} ${String(b === undefined)} ${String(b === null)}`);
