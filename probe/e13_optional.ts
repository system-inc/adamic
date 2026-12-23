type Wide = { readonly v?: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const held: { readonly v?: string } = {}; const s: string | undefined = give(held); const full: { readonly v?: number } = { v: 3 }; const n: number | undefined = give(full); console.log(String(s) + String(n));
