type Wide = { readonly v: string | Date };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const m: Date = give({ v: new Date(5) }); console.log(String(m.getTime()));
