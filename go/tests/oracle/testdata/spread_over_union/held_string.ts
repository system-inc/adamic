type Wide = { readonly v: string | number };
const held: { readonly v: string } = { v: 's' + String(1) };
const list: Wide[] = [];
list.push(held);
for (const one of list) {
    const next = { ...one, v: 5 };
    console.log(String(next.v + 1) + held.v);
}
