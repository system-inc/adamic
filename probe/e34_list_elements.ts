type Wide = { readonly v: string | readonly (string | number)[] };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const made: { readonly v: readonly number[] } = { v: [4660] }; const l: readonly number[] = give(made); console.log(String(l[0]));
