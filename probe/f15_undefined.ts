type Wide = { readonly v: string | number[] | undefined };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const made: { readonly v: number[] | undefined } = { v: undefined }; const s: number[] | undefined = give(made); const full: { readonly v: number[] | undefined } = { v: [4] }; const t = give(full); console.log((s === undefined ? 'undefined' : 'list') + (t === undefined ? 'undefined' : String(t[0])));
