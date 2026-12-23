function none<T extends object>(): { readonly v: Partial<T> } {
    return { v: {} };
}
const got: { readonly v: Partial<Map<string, number>> } = none<Map<string, number>>();
console.log(String(got.v.size ?? 7));
