type Wide = { readonly v: string | number };
type Bare = { readonly v: number };
const held: Bare = { v: 4660 };
const list: readonly Bare[] = [{ v: 4660 }, { v: 2 }];
const show = (one: Wide): string => String(one.v);
function* make(): Generator<Wide, void, undefined> { yield held; }
for (const one of make()) console.log(String(one.v));
