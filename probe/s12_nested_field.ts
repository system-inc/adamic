type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
type Wide = { readonly v: string | number };
const a: One = { kind: 'a', v: 4660 };
const b: One = { kind: 'b', v: 'x' };
const say = (one: Wide): string => String(one.v);
type Outer = { readonly inner: Wide; readonly tag: string | number };
const outer: Outer = { inner: { v: 7 }, tag: 't' };
const next: Outer = { ...outer, inner: { ...outer.inner, v: 'deep' }, tag: 9 };
console.log(String(next.inner.v) + String(next.tag) + String(outer.inner.v) + String(outer.tag));
