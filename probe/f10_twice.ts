type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function outer<T extends Wide>(from: T): T['v'] { return give<T>(from); }
const s: string = outer(st); const n: O = outer(ob);
console.log(s + String(n.n));
