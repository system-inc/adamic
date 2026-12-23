function none<T extends object>(): { readonly v: Partial<T> } {
    return { v: {} };
}
const got: { readonly v: Partial<Map<string, number>> } = none<Map<string, number>>();
console.log(got.v.size ?? 7);
