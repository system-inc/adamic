enum Kind { A = 1, B = 2 }
type Wide = { readonly v: string | Kind };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const k: Kind = give({ v: Kind.B as Kind }); console.log(String(k === Kind.B));
