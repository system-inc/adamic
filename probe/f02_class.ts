type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
class Holder<T extends Wide> { readonly from: T; constructor(from: T) { this.from = from; } get(): T['v'] { return this.from.v; } }
const s: string = new Holder(st).get(); const n: O = new Holder(ob).get();
console.log(s + String(n.n));
