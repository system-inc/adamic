function same<T extends { readonly v: string | number }, K extends 'v'>(from: T, key: K): { [P in K]: T[P] } {
    return from;
}
const held: { readonly v: string } = { v: 'hello' };
const wide: { readonly v: string | number } = held;
const seen: { v: string | number } = same<{ readonly v: string | number }, 'v'>(wide, 'v');
seen.v = 4660;
console.log(held.v.slice(1));
