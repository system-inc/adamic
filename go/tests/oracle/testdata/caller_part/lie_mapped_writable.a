function writable<T extends object>(from: T): { -readonly [P in keyof T]: T[P] } {
    return from;
}
const held: { readonly v: string } = { v: 'hello' };
const wide: { readonly v: string | number } = held;
const seen: { v: string | number } = writable<{ readonly v: string | number }>(wide);
seen.v = 4660;
console.log(held.v.slice(1));
