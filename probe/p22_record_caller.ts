function none<T extends object>(): { readonly v: Partial<T> } {
    return { v: {} };
}
const got: { readonly v: Partial<Record<string, number>> } = none<Record<string, number>>();
const key = ['a', 'b'].join('');
console.log(`${String(got.v[key] ?? 7)} ${String(Object.keys(got.v).length)}`);
