type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
function run<T extends Wide>(from: T, use: (v: T['v']) => string): string { return use(from.v); }
console.log(run({ v: text }, (v) => v.toUpperCase()) + run({ v: 5 }, (v) => v.toFixed(1)));
