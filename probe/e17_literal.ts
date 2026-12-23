type Wide = { readonly v: 'a' | 'b' | 1 | 2 };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const one: { readonly v: 'a' } = { v: 'a' }; const two: { readonly v: 1 | 2 } = { v: 2 }; const s: 'a' = give(one); const n: 1 | 2 = give(two); console.log(s + String(n));
