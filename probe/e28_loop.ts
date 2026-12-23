type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
let total = 0; for (let i = 0; i < 20000; i++) { const s: string = give({ v: 'n'.repeat(i % 3) + String(i) }); total += s.length; const n: number = give({ v: i }); total += n; } console.log(String(total));
