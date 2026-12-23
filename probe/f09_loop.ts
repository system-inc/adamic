type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
let total = 0; for (let i = 0; i < 20000; i++) { const one: { readonly v: string } = { v: 'n'.repeat(i % 3) + String(i) }; const s: string = give(one); total += s.length; const two: { readonly v: O } = { v: { n: i } }; const n: O = give(two); total += n.n; } console.log(String(total));
