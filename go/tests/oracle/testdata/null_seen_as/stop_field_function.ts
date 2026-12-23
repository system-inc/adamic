function say(from: { readonly v: (() => string) | string | null }): string {
    return from.v === null ? 'null' : 'there';
}
const held: { readonly v: (() => string) | null } = { v: null };
console.log(say(held));
