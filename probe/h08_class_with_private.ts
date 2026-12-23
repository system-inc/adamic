class Count { #v: number = 1; readonly v: string | number = 4660; read(): number { return this.#v; } }
type Wide = { readonly v: string | number };
const bare: { readonly v: number } = { v: 1 };
const wides: Wide[] = [];
const count = new Count();
wides.push(count);
console.log(wides.map((one) => String(one.v)).join() + String(count.read()) + String(bare.v));
