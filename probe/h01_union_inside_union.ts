type Inner = { readonly v: string | number };
type Outer = { readonly inner: Inner | string };
const bareInner: { readonly inner: number; readonly v: number } = { inner: 1, v: 1 };
function read(one: Outer): string { return typeof one.inner === 'string' ? one.inner : String(one.inner.v); }
console.log(read({ inner: { v: 4660 } }) + read({ inner: 'a' }) + String(bareInner.v));
