type Wide = { readonly v: string | number };
type Bare = { readonly v: number };
const held: Bare = { v: 4660 };
const list: readonly Bare[] = [{ v: 4660 }, { v: 2 }];
const show = (one: Wide): string => String(one.v);
const outer: { readonly inner: Bare; readonly name: string } = { inner: held, name: 'a' };
const wide: { readonly inner: Wide; readonly name: string } = { ...outer };
console.log(String(wide.inner.v));
