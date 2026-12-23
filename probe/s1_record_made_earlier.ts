function none<T extends object>(): { readonly v: Partial<T> } {
    const made = {};
    return { v: made };
}
const got: { readonly v: Partial<Record<string, number>> } = none<Record<string, number>>();
const key = ['a', 'b'].join('');
console.log(`${String(got.v[key] ?? 7)} ${String(Object.keys(got.v).length)}`);
