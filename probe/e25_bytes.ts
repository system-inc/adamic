type Wide = { readonly v: string | Uint8Array };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const m: Uint8Array = give({ v: new Uint8Array([7]) }); console.log(String(m[0]));
