function none<T extends object>(): { readonly v: Partial<T> } {
    return { v: {} };
}
const got: { readonly v: Partial<Record<string, number>> } = none<Record<string, number>>();
const key = ['a', 'b'].join('');
console.log(got.v[key] ?? 7, Object.keys(got.v).length);
