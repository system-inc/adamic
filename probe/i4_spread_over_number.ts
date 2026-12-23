type Wide = { readonly v: string | number };
const held: { readonly v: string } = { v: 'hello' };
const wides: Wide[] = [];
wides.push(held);
for (const one of wides) {
    const next: Wide = { ...one, v: 4660 };
    console.log(String(next.v));
}
