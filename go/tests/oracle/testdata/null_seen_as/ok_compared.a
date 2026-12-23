const held: { readonly v: readonly number[] | null } = { v: null };
function same(left: readonly number[] | string | null, right: readonly number[] | null): string {
    return String(left === right);
}
console.log(same(null, held.v) + same('a', held.v));
