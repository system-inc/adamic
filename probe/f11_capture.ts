type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function lazy<T extends Wide>(from: T): () => T['v'] { return () => from.v; }
const fs: () => string = lazy(st); const s = fs(); const fn: () => O = lazy(ob); const n = fn();
console.log(s + String(n.n));
