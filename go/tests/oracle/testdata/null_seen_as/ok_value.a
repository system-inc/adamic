function say(one: readonly number[] | string | null): string {
    return one === null ? 'null' : 'there';
}
const held: { readonly v: readonly number[] | null } = { v: null };
console.log(say(held.v));
