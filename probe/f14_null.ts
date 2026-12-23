type Wide = { readonly v: string | number[] | null };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const made: { readonly v: string | null } = { v: null }; const s: string | null = give(made); console.log(s === null ? 'null' : s);
