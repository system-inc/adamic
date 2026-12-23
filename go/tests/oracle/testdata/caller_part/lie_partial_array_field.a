function none<T extends object>(): { readonly v: Partial<T> } {
    return { v: {} };
}
const got: { readonly v: readonly (string | undefined)[] } = none<readonly string[]>();
console.log(String(got.v.slice(0, 1).length));
