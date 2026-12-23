type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
function or<T extends Wide>(from: T, other: T['v'] = from.v): T['v'] { return other; }
const s: string = or({ v: text }); const n: number = or({ v: 5 }, 6); console.log(s + String(n));
