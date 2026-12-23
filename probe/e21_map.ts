type Wide = { readonly v: string | Map<string, number> };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const m: Map<string, number> = give({ v: new Map([['a', 1]]) }); console.log(String(m.get('a')));
