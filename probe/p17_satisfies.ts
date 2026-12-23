function none<T>(): { readonly v: Partial<T> } {
    return { v: {} satisfies Partial<T> };
}
const got: { readonly v: string } = none<string>();
console.log(got.v.slice(0, 1));
