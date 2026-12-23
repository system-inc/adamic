function read(from: { readonly v: string | boolean | undefined }): string {
    return String(from.v);
}
const held: { readonly v: boolean | undefined } = { v: true };
console.log(read(held));
