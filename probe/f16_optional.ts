type Wide = { readonly v?: string | number[] };
function give<T extends Wide>(from: T): T['v'] | undefined { return from.v; }
const made: { readonly v?: string } = {}; const s: string | undefined = give(made); const full: { readonly v?: string } = { v: 'a' }; const t = give(full); console.log((s === undefined ? 'undefined' : s) + (t === undefined ? 'undefined' : t));
