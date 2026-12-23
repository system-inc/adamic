type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
function choose<T extends Wide>(one: T, on: boolean): T['v'] { return on ? one.v : (one.v); }
const s: string = choose({ v: text }, true); const n: number = choose({ v: 5 }, false); console.log(s + String(n));
