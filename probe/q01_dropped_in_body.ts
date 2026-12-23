function put<T extends { readonly v: string | number }>(from: T, other: T): void {
    const seen: { -readonly [P in keyof T]: T[P] } = from;
    seen.v = other.v;
}
const held: { readonly v: string } = { v: 'hello' };
const wide: { readonly v: string | number } = held;
put<{ readonly v: string | number }>(wide, { v: 4660 });
console.log(held.v.slice(1));
