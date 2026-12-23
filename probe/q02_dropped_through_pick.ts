function writable<T extends object, K extends keyof T>(from: T, key: K): { -readonly [P in K]: T[P] } {
    return from;
}
const held: { readonly v: string } = { v: 'hello' };
const wide: { readonly v: string | number } = held;
const seen: { v: string | number } = writable<{ readonly v: string | number }, 'v'>(wide, 'v');
seen.v = 4660;
console.log(held.v.slice(1));
