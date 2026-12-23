type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
const s: string = give(st); const n: O = give(ob); const both: string | O = give<Wide>({ v: text }); console.log(typeof both);
console.log(s + String(n.n));
