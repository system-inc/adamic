type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
class Holder<T extends Wide> { readonly from: T; constructor(from: T) { this.from = from; } get(): T['v'] { return this.from.v; } }
const s: string = new Holder({ v: text }).get(); const n: number = new Holder({ v: 7 }).get(); console.log(s + String(n));
