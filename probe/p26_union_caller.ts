function none<T>(): { readonly v: Partial<T> } {
    return { v: {} };
}
const got: { readonly v: string | { readonly name?: string } } = none<string | { readonly name: string }>();
console.log(typeof got.v === 'string' ? got.v.slice(0, 1) : (got.v.name ?? 'none'));
