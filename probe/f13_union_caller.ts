type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
type One = { readonly v: string } | { readonly v: O };
const ones: readonly One[] = [st, ob];
for (const one of ones) { const got = give(one); console.log(typeof got === 'string' ? got : String(got.n)); }
