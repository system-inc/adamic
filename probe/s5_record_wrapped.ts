function none<T extends object>(): { readonly v: Partial<T> } {
    return { v: {} };
}
function outer<T extends object>(from: T): { readonly v: Partial<T> } {
    return none<T>();
}
const got: { readonly v: Partial<Record<string, number>> } = outer<Record<string, number>>({ a: 1 });
const key = ['', 'a'].join('');
console.log(String(got.v[key] ?? 7));
