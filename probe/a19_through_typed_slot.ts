function read<T extends { readonly v: string | number }>(from: T): string {
    return String(from.v);
}
const seen: (from: { readonly v: number }) => string = read;
console.log(seen({ v: 4660 }));
