type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function keep<T extends Wide>(from: T): Map<string, T['v']> { const kept = new Map<string, T['v']>(); kept.set('a', from.v); return kept; }
const ms: Map<string, string> = keep(st); const s = ms.get('a') ?? 'none'; const mo: Map<string, O> = keep(ob); const n = mo.get('a') ?? { n: 0 };
console.log(s + String(n.n));
