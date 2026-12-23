type Wide = { readonly v: readonly number[] | string | null };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1] };
const list: readonly Bare[] = [held, full];
const show = (one: Wide): string => String(one.v === null) + String(one.v === undefined);
class Box { readonly name: string = 'b'; }
type Held = { readonly v: Box | null };
type Seen = { readonly v: Box | string | null };
function read(one: Seen): string { return String(one.v === null) + String(one.v === undefined); }
const none: Held = { v: null };
const wides = new Map<string, Seen>();
wides.set('a', none);
const got = wides.get('a');
console.log(got === undefined ? 'none' : read(got));
