type Wide = { readonly v: string | number };
const bare: { readonly v: number } = { v: 1 };
const wide: Wide = { v: 2 };
const text: { readonly v: string } = { v: 'a' };
const wides: Wide[] = [];
wides.push(wide);
wides.push(text);
console.log(wides.map((one) => String(one.v)).join() + String(bare.v));
