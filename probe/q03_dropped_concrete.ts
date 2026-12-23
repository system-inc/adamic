function writable(from: { readonly v: string | number }): { v: string | number } {
    return from;
}
const held: { readonly v: string } = { v: 'hello' };
const seen: { v: string | number } = writable(held);
seen.v = 4660;
console.log(held.v.slice(1));
