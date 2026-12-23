function same<T extends { readonly v: string | number }, S extends T>(from: S): string {
    return String(from.v);
}
const held: { readonly v: number } = { v: 4660 };
console.log(same<{ readonly v: string | number }, { readonly v: number }>(held));
