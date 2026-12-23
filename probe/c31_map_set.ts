type Wide = { readonly v: string | number };
type Bare = { readonly v: number };
const held: Bare = { v: 4660 };
const list: readonly Bare[] = [{ v: 4660 }, { v: 2 }];
const show = (one: Wide): string => String(one.v);
const wides = new Map<string, Wide>();
wides.set('a', held);
console.log(String(wides.get('a')?.v));
