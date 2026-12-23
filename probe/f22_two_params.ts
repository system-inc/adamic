type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function first<A extends Wide, B extends Wide>(a: A, b: B): [A['v'], B['v']] { return [a.v, b.v]; }
const got: [string, O] = first(st, ob); const s = got[0]; const n = got[1];
console.log(s + String(n.n));
