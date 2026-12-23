type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function list<T extends Wide>(from: T): readonly T['v'][] { return [from.v, from.v]; }
const ls: readonly string[] = list(st); const s = ls.join(); const lo: readonly O[] = list(ob); const n = lo[1]!;
console.log(s + String(n.n));
