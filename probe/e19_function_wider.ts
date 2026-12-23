type Wide = { readonly v: string | ((n: number) => string) };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const f: () => string = give({ v: () => 'called' }); console.log(f());
