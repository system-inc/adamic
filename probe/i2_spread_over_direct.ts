type Wide = { readonly v: string | number };
const held: { readonly v: number } = { v: 4660 };
const wides: Wide[] = [];
wides.push(held);
for (const one of wides) {
    const next: Wide = { ...one, v: 'x' };
    console.log(String(next.v));
}
