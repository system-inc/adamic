type Wide = { readonly v: string | number | undefined };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const none: { readonly v: number | undefined } = { v: undefined }; const n: number | undefined = give(none); const some: { readonly v: number | undefined } = { v: 2 }; const m: number | undefined = give(some); console.log(String(n) + String(m));
