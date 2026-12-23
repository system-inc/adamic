type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
function show<T extends Wide>(from: T): string { const v: T['v'] = from.v; return typeof v === 'string' ? v : 'object'; }
console.log(show(st) + show(ob));
