type Wide = { readonly v: string | boolean | undefined };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const none: { readonly v: boolean | undefined } = { v: undefined }; const n: boolean | undefined = give(none); const some: { readonly v: boolean | undefined } = { v: false }; const m: boolean | undefined = give(some); console.log(String(n) + String(m));
