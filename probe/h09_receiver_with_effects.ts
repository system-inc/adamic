let calls = 0;
type Wide = { readonly v: string | number };
const bare: { readonly v: number } = { v: 1 };
function make(): Wide { calls += 1; return { v: 'a' }; }
console.log(String(make().v) + String(calls) + String(bare.v));
