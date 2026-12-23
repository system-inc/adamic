function read<T extends { readonly v: string | number | undefined }>(from: T): string {
    return String(from.v);
}
const held: { readonly v: number | undefined } = { v: 4660 };
console.log(read<{ readonly v: number | undefined }>(held));
