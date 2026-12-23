class Count { get v(): number { return 4660; } }
type Wide = { readonly v: string | number };
const wides: Wide[] = [];
wides.push(new Count());
console.log(wides.map((one) => String(one.v)).join());
