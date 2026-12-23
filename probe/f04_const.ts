type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function hold<T extends Wide>(from: T): T['v'] { const made = from.v; const again = made; return again; }
const s: string = hold(st); const n: O = hold(ob);
console.log(s + String(n.n));
