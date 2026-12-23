type Wide = { readonly v: readonly number[] | string | null };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1] };
const list: readonly Bare[] = [held, full];
const show = (one: Wide): string => String(one.v === null) + String(one.v === undefined);
async function make(): Promise<Bare> { return { v: null }; }
async function read(from: Promise<Wide>): Promise<string> { return show(await from); }
console.log(await read(make()));
