type Deep = { readonly a: { readonly b: string | number[] } };
function give<T extends Deep>(from: T): T['a']['b'] { return from.a.b; }
const s: string = give({ a: { b: 'x'.repeat(3) } }); const l: number[] = give({ a: { b: [1, 2] } }); console.log(s + String(l.length));
