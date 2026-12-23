type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
function hold<T extends Wide>(from: T): T['v'] { const made = from.v; return made; }
const s: string = hold({ v: text }); const n: number = hold({ v: 5 }); console.log(s + String(n));
