type Seen = { readonly v?: string | number };
const record: Record<string, string | number> = { v: 4660 };
const bare: { readonly v: number } = { v: 1 };
const seens: Seen[] = [];
seens.push(record);
console.log(seens.map((one) => String(one.v)).join() + String(bare.v));
