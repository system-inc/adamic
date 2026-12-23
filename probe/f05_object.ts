type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function wrap<T extends Wide>(from: T): { readonly w: T['v'] } { return { w: from.v }; }
const s: string = wrap(st).w; const n: O = wrap(ob).w;
console.log(s + String(n.n));
