type Wide = { readonly v: string | number };
type Bare = { readonly v: number };
const held: Bare = { v: 4660 };
const list: readonly Bare[] = [{ v: 4660 }, { v: 2 }];
const show = (one: Wide): string => String(one.v);
let wide: Wide = { v: 'a' };
const outer: { readonly inner: Bare } = { inner: held };
({ inner: wide } = outer);
console.log(String(wide.v));
