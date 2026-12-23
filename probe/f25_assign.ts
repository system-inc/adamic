type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function last<T extends Wide>(froms: readonly T[], start: T): T['v'] { let kept: T['v'] = start.v; for (const from of froms) { kept = from.v; } return kept; }
const s: string = last([st], st); const n: O = last([ob], ob);
console.log(s + String(n.n));
