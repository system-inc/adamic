type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
type One = { readonly v: string } | { readonly v: number };
const ones: readonly One[] = [{ v: text }, { v: 4660 }];
console.log(ones.map((one) => String(give(one))).join());
