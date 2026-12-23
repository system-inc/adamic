type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const s: string = give({ v: text }); const n: number = give({ v: 4660 }); const w: string | number = give({ v: text } as Wide);
console.log(s + String(n) + String(w));
