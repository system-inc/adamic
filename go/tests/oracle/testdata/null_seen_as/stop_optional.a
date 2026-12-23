const held: { readonly v: readonly number[] | null } = { v: null };
function say(from: { readonly v: readonly number[] | null } | undefined): string {
    return from?.v === null ? 'null' : 'other';
}
console.log(say(held) + say(undefined));
