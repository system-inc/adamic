type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function run<T extends Wide>(from: T, use: (v: T['v']) => string): string { return use(from.v); }
console.log(run(st, (v) => v.toUpperCase()) + run(ob, (v) => String(v.n)));
