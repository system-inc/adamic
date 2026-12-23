function same<T extends { readonly v: string | number }>(from: T): { [P in 'v']: T[P] } {
    return from;
}
const held: { readonly v: string } = { v: 'hello' };
const wide: { readonly v: string | number } = held;
const seen: { v: string | number } = same<{ readonly v: string | number }>(wide);
seen.v = 4660;
console.log(held.v.slice(1));
