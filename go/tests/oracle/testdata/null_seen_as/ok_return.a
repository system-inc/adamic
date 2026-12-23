const held: { readonly v: readonly number[] | null } = { v: null };
function make(): readonly number[] | string | null {
    return held.v;
}
console.log(make() === null ? 'null' : 'there');
