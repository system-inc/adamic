class Reader {
    read<T extends { readonly v: string | number }>(from: T): string {
        return String(from.v);
    }
}
const held: { readonly v: number } = { v: 4660 };
console.log(new Reader().read<{ readonly v: number }>(held));
