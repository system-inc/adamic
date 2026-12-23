type Wide = { readonly v: string | Promise<number> };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
async function main(): Promise<void> { const m: Promise<number> = give({ v: Promise.resolve(5) }); console.log(String(await m)); }
void main();
