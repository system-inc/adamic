type Wide = { readonly v: string | number };
type Bare = { readonly v: number };
const held: Bare = { v: 4660 };
const list: readonly Bare[] = [{ v: 4660 }, { v: 2 }];
const show = (one: Wide): string => String(one.v);
const pick: boolean = list.length > 1;
const wide: Wide = pick ? held : { v: 'a' };
console.log(String(wide.v));
