type Wide = { readonly v: string | boolean };
const held: { readonly v: boolean } = { v: true };
const list: Wide[] = [];
list.push(held);
for (const one of list) {
    const next = { ...one, v: 'x' };
    console.log(next.v + String(held.v));
}
