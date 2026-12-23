type A = { readonly a: number };
type B = { readonly a: number; readonly b: string };
function give<T extends { readonly v: string | A }>(from: T): T['v'] { return from.v; }
const made: { readonly v: B } = { v: { a: 1, b: 'q'.repeat(2) } }; const got: B = give(made); console.log(got.b + String(got.a));
