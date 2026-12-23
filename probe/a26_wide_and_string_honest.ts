function read<T extends { readonly v: string | number }>(from: T): string {
    return String(from.v);
}
const wide: { readonly v: string | number } = { v: 4660 };
const text: { readonly v: string } = { v: 'hello' };
console.log(read<{ readonly v: string | number }>(wide) + read<{ readonly v: string }>(text));
