function say(from: { readonly v: readonly number[] | null | undefined }): string {
    return from.v === null ? 'null' : 'there';
}
const held: { readonly v: readonly number[] | null } = { v: null };
console.log(say(held));
