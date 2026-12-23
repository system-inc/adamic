type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
function copy<T extends Wide>(from: T): { readonly a: T['v']; readonly b: T['v'] } { const v = from.v; return { a: v, b: from.v }; }
const got = copy({ v: text }); const both: string = got.a + got.b; console.log(both);
