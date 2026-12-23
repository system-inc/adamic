function read(from: { readonly v: string | number | undefined }): string {
    return String(from.v);
}
const held: { readonly v: number | undefined } = { v: 4660 };
console.log(read(held));
