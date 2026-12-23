type Wide = { readonly v: string | readonly [number, string] };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const made: { readonly v: readonly [number, string] } = { v: [1, 'a'] }; const m: readonly [number, string] = give(made); console.log(String(m[0]) + m[1]);
