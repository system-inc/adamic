type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function keep<T extends Wide>(from: T, into: T['v'][]): void { into.push(from.v); }
const ls: string[] = []; keep(st, ls); const s = ls.join(); const lo: O[] = []; keep(ob, lo); const n = lo[0]!;
console.log(s + String(n.n));
