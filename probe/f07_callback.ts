type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function all<T extends Wide>(from: readonly T[]): T['v'][] { return from.map((one): T['v'] => one.v); }
const ls: string[] = all([st, st]); const s = ls.join(); const lo: O[] = all([ob]); const n = lo[0]!;
console.log(s + String(n.n));
