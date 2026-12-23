type Wide = { readonly v: string | number };
type Bare = { readonly v: number };
const held: Bare = { v: 4660 };
const list: readonly Bare[] = [{ v: 4660 }, { v: 2 }];
const show = (one: Wide): string => String(one.v);
const maybe: Bare | undefined = list[0];
const wide: Wide = maybe ?? { v: 'a' };
console.log(String(wide.v));
