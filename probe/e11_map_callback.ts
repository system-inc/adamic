type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
function all<T extends Wide>(from: readonly T[]): T['v'][] { return from.map((one): T['v'] => one.v); }
const s: string[] = all([{ v: text }, { v: 'c' }]); const n: number[] = all([{ v: 5 }]); console.log(s.join() + String(n[0]! + 1));
