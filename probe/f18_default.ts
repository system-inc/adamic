type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function or<T extends Wide>(from: T, other: T['v'] = from.v): T['v'] { return other; }
const s: string = or(st, 'given'); const n: O = or(ob);
console.log(s + String(n.n));
