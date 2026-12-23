type Wide = { readonly v: string | Set<number> };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const m: Set<number> = give({ v: new Set([1, 2]) }); console.log(String(m.size));
