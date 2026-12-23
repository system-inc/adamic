type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
async function later<T extends Wide>(from: T): Promise<T['v']> { return from.v; }
async function main(): Promise<void> { const s: string = await later(st); const n: O = await later(ob);
console.log(s + String(n.n)); }
void main();
