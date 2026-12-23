type Wide = { readonly v: string | number };
const held: { readonly v: number } = { v: 4660 };
const list: Wide[] = [];
list.push(held);
for (const one of list) {
    const next = { ...one, v: undefined };
    console.log(String(next.v) + String(held.v));
}
