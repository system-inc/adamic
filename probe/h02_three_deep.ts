type Leaf = { readonly v: string | number };
type Middle = { readonly v: Leaf | string };
type Top = { readonly v: Middle | string };
const bare: { readonly v: number } = { v: 1 };
function read(one: Top): string {
    if (typeof one.v === 'string') return one.v;
    if (typeof one.v.v === 'string') return one.v.v;
    return String(one.v.v.v);
}
console.log(read({ v: { v: { v: 4660 } } }) + String(bare.v));
