type Deep = { readonly a: { readonly b: string } | string };
function give<T extends Deep>(from: T): T['a'] { return from.a; }
const got: { readonly b: string } = give({ a: { b: 'x'.repeat(3) } }); console.log(got.b);
