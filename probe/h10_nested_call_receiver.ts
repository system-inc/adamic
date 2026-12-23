let calls = 0;
type Wide = { readonly v: string | number };
type Outer = { readonly inner: Wide | string };
const bare: { readonly v: number; readonly inner: number } = { v: 1, inner: 2 };
function make(): Outer { calls += 1; return { inner: { v: 'a' } }; }
const got = make().inner;
console.log((typeof got === 'string' ? got : String(got.v)) + String(calls) + String(bare.v + bare.inner));
