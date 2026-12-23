type Wide = { readonly v: string | (() => string) };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const sign = '!'.repeat(2); const f: () => string = give({ v: () => sign }); console.log(f());
