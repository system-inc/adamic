const held: { readonly v: readonly number[] | null } = { v: null };
function same(left: readonly number[] | null, right: readonly number[] | undefined): string {
    return String(left === right);
}
const one: readonly number[] = [1];
console.log(same(held.v, undefined) + same(one, one));
