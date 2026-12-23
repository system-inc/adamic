function say(from: { readonly v: ReadonlyMap<string, number> | string | null }): string {
    return from.v === null ? 'null' : 'there';
}
const held: { readonly v: ReadonlyMap<string, number> | null } = { v: null };
console.log(say(held));
