type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function choose<T extends Wide>(one: T, two: T, on: boolean): T['v'] { return on ? one.v : (two.v); }
const s: string = choose(st, st, true); const n: O = choose(ob, ob, false);
console.log(s + String(n.n));
