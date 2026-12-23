type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
function lazy<T extends Wide>(from: T): () => T['v'] { return () => from.v; }
const s: () => string = lazy({ v: text }); const n: () => number = lazy({ v: 5 }); console.log(s() + String(n()));
