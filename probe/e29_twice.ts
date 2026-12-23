type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
function outer<T extends Wide>(from: T): T['v'] { return give<T>(from); }
const s: string = outer({ v: text }); const n: number = outer({ v: 5 }); console.log(s + String(n));
