type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
function wrap<T extends Wide>(from: T): { readonly w: T['v'] } { return { w: from.v }; }
const s: string = wrap({ v: text }).w; const n: number = wrap({ v: 5 }).w; console.log(s + String(n));
