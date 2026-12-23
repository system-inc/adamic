type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function pair<T extends Wide>(from: T): readonly [T['v'], T['v']] { return [from.v, from.v]; }
const ps: readonly [string, string] = pair(st); const s = ps[0] + ps[1]; const po: readonly [O, O] = pair(ob); const n = po[1];
console.log(s + String(n.n));
