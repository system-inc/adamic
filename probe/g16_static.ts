class Count { static readonly v: number = 4660; }
type Wide = { readonly v: string | number };
const wides: Wide[] = [];
wides.push(Count);
console.log(wides.map((one) => String(one.v)).join());
