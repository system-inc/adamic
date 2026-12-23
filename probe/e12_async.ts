type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
async function later<T extends Wide>(from: T): Promise<T['v']> { return from.v; }
async function main(): Promise<void> { const s: string = await later({ v: text }); const n: number = await later({ v: 5 }); console.log(s + String(n)); }
void main();
