type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function copy<T extends Wide>(from: T): { readonly a: T['v']; readonly b: T['v'] } { const v = from.v; return { a: v, b: from.v }; }
const got = copy(st); const s: string = got.a + got.b; const more = copy(ob); const n: O = more.b;
console.log(s + String(n.n));
