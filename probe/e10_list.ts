type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
function list<T extends Wide>(from: T): readonly T['v'][] { return [from.v, from.v]; }
const s: readonly string[] = list({ v: text }); const n: readonly number[] = list({ v: 5 }); console.log(s.join() + n.map((x) => x + 1).join());
