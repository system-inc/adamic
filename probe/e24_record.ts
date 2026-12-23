type Wide = { readonly v: string | Record<string, number> };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const made: { readonly v: Record<string, number> } = { v: { a: 1 } }; const m: Record<string, number> = give(made); console.log(String(m['a']));
